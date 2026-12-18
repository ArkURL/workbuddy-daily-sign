package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type modelsLoadedMsg struct {
	options []modelOption
}

type queryProgressMsg struct {
	index  int
	total  int
	result queryResult
}

type queryStreamMsg struct {
	ch <-chan queryProgressMsg
}

type queryDoneMsg struct{}

type queryResult struct {
	Name string
	Info string
}

type tuiModel struct {
	accounts      []account
	spinner       spinner.Model
	input         textinput.Model
	models        []modelOption
	filtered      []modelOption
	cursor        int
	stage         string
	width         int
	height        int
	selected      string
	selectedRealm string
	realmFilter   string
	realmTab      string
	limit         int
	searchMode    bool
	filterName    string
	force         bool
	cache         map[string]int64
	results       []queryResult
	pinned        map[string]bool
	pinnedOrder   []string
	progress      int
	total         int
	stream        <-chan queryProgressMsg
}

func newTUIModel(accounts []account, limit int, filterName string, force bool, realmFilter string) tuiModel {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))
	input := textinput.New()
	input.Placeholder = "输入关键字过滤模型…"
	input.CharLimit = 64
	input.Width = 32
	return tuiModel{
		accounts:    accounts,
		spinner:     s,
		input:       input,
		stage:       "loading",
		width:       80,
		height:      24,
		limit:       limit,
		filterName:  filterName,
		force:       force,
		realmFilter: realmFilter,
		cache:       loadResetCache(),
		pinned:      loadPinnedMap(),
		pinnedOrder: loadPinnedModels(),
	}
}

func loadPinnedMap() map[string]bool {
	result := map[string]bool{}
	for _, key := range loadPinnedModels() {
		result[key] = true
	}
	return result
}

func (m tuiModel) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, m.loadModels)
}

func (m tuiModel) loadModels() tea.Msg {
	return modelsLoadedMsg{options: discoverAllModelOptions(m.accounts)}
}

func (m *tuiModel) applyFilter() {
	needle := m.input.Value()
	m.filtered = nil
	matches := func(model modelOption) bool {
		if m.realmTab != "" && model.Realm != m.realmTab {
			return false
		}
		return needle == "" || containsFold(model.ID, needle)
	}
	seen := map[string]bool{}
	for _, key := range m.pinnedOrder {
		for _, model := range m.models {
			if modelKey(model) == key && matches(model) {
				m.filtered = append(m.filtered, model)
				seen[key] = true
				break
			}
		}
	}
	for _, model := range m.models {
		key := modelKey(model)
		if !seen[key] && matches(model) {
			m.filtered = append(m.filtered, model)
		}
	}
	m.cursor = 0
}

func (m tuiModel) accountSelected(i int) bool {
	if m.filterName != "" && m.accounts[i].Name != m.filterName {
		return false
	}
	st := m.accounts[i].State
	if st.Endpoint == "" {
		st.Endpoint = defaultEndpoint
	}
	realm := realmOf(&st)
	if m.realmFilter != "" && realm != m.realmFilter {
		return false
	}
	if m.selectedRealm != "" && realm != m.selectedRealm {
		return false
	}
	return true
}

func (m tuiModel) countTargets() int {
	count := 0
	for i := range m.accounts {
		if m.accountSelected(i) {
			count++
		}
	}
	return count
}

func (m tuiModel) startQueries() tea.Msg {
	targets := []int{}
	for i := range m.accounts {
		if m.accountSelected(i) {
			targets = append(targets, i)
		}
	}
	ch := make(chan queryProgressMsg, len(targets)+1)
	go func() {
		total := len(targets)
		for n, index := range targets {
			acc := &m.accounts[index]
			st := &acc.State
			if st.Endpoint == "" {
				st.Endpoint = defaultEndpoint
			}
			if needsRefresh(st) && st.RefreshToken != "" {
				_ = refresh(st)
			}
			info := checkModelReset(st, m.selected, m.cache, m.force)
			ch <- queryProgressMsg{
				index:  n + 1,
				total:  total,
				result: queryResult{Name: acc.Name, Info: info},
			}
		}
		saveResetCache(m.cache)
		close(ch)
	}()
	return queryStreamMsg{ch: ch}
}

func nextQueryMsg(ch <-chan queryProgressMsg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return queryDoneMsg{}
		}
		return msg
	}
}

func containsFold(text, needle string) bool {
	if needle == "" {
		return true
	}
	for i := 0; i+len(needle) <= len(text); i++ {
		match := true
		for j := 0; j < len(needle); j++ {
			a, b := text[i+j], needle[j]
			if a >= 'A' && a <= 'Z' {
				a += 32
			}
			if b >= 'A' && b <= 'Z' {
				b += 32
			}
			if a != b {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func (m tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case modelsLoadedMsg:
		if m.stage == "loading" {
			m.stage = "select"
			options := msg.options
			if m.realmFilter != "" {
				filtered := make([]modelOption, 0, len(options))
				for _, option := range options {
					if option.Realm == m.realmFilter {
						filtered = append(filtered, option)
					}
				}
				options = filtered
			}
			m.models = limitModelOptions(options, m.limit)
			m.applyFilter()
		}
		return m, nil

	case queryStreamMsg:
		m.stream = msg.ch
		m.progress = 0
		return m, nextQueryMsg(msg.ch)

	case queryProgressMsg:
		m.results = append(m.results, msg.result)
		m.progress, m.total = msg.index, msg.total
		return m, nextQueryMsg(m.stream)

	case queryDoneMsg:
		m.stage = "result"
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		}
		if m.stage == "result" {
			if msg.String() == "enter" {
				m.stage = "select"
				m.results = nil
				m.progress, m.total = 0, 0
				m.searchMode = false
				m.input.Blur()
			}
			return m, nil
		}
		if m.stage != "select" {
			return m, nil
		}
		if msg.String() == "tab" {
			if m.realmFilter == "" {
				switch m.realmTab {
				case "":
					m.realmTab = "cn"
				case "cn":
					m.realmTab = "intl"
				default:
					m.realmTab = ""
				}
				m.applyFilter()
			}
			return m, nil
		}
		if m.searchMode {
			switch msg.String() {
			case "esc":
				m.searchMode = false
				m.input.Blur()
				return m, nil
			case "enter":
				if len(m.filtered) > 0 {
					m.selected = m.filtered[m.cursor].ID
					m.selectedRealm = m.filtered[m.cursor].Realm
					m.stage = "query"
					m.total = m.countTargets()
					m.progress = 0
					return m, m.startQueries
				}
			}
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			m.applyFilter()
			return m, cmd
		}
		switch msg.String() {
		case "/":
			m.searchMode = true
			return m, m.input.Focus()
		case "f":
			m.force = !m.force
		case "p":
			if len(m.filtered) > 0 {
				item := m.filtered[m.cursor]
				key := modelKey(item)
				if m.pinned == nil {
					m.pinned = map[string]bool{}
				}
				if m.pinned[key] {
					delete(m.pinned, key)
					nextOrder := make([]string, 0, len(m.pinnedOrder))
					for _, existing := range m.pinnedOrder {
						if existing != key {
							nextOrder = append(nextOrder, existing)
						}
					}
					m.pinnedOrder = nextOrder
				} else {
					m.pinned[key] = true
					m.pinnedOrder = append(m.pinnedOrder, key)
				}
				savePinnedModels(m.pinnedOrder)
				m.applyFilter()
				for i, option := range m.filtered {
					if modelKey(option) == key {
						m.cursor = i
						break
					}
				}
			}
		case "enter":
			if len(m.filtered) > 0 {
				m.selected = m.filtered[m.cursor].ID
				m.selectedRealm = m.filtered[m.cursor].Realm
				m.stage = "query"
				m.total = m.countTargets()
				m.progress = 0
				return m, m.startQueries
			}
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.filtered)-1 {
				m.cursor++
			}
		}
	}
	return m, nil
}

func (m tuiModel) box() lipgloss.Style {
	width := m.width - 4
	if width < 40 {
		width = 40
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("63")).
		Padding(0, 1).
		Width(width)
}

func (m tuiModel) loadingView(message string) string {
	content := lipgloss.NewStyle().
		Foreground(lipgloss.Color("86")).
		Bold(true).
		Render(m.spinner.View() + " " + message)
	return lipgloss.PlaceHorizontal(m.width, lipgloss.Center, m.box().Render(content))
}

func (m tuiModel) realmCount(realm string) int {
	count := 0
	for _, option := range m.models {
		if realm == "" || option.Realm == realm {
			count++
		}
	}
	return count
}

func (m tuiModel) renderTabs() string {
	type tab struct {
		key   string
		label string
	}
	tabs := []tab{{"", "全部"}, {"cn", "国内版"}, {"intl", "国际版"}}
	active := lipgloss.NewStyle().Foreground(lipgloss.Color("86")).Bold(true)
	inactive := lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	parts := make([]string, 0, len(tabs))
	for _, item := range tabs {
		label := fmt.Sprintf("%s %d", item.label, m.realmCount(item.key))
		if item.key == m.realmTab {
			parts = append(parts, active.Render("["+label+"]"))
		} else {
			parts = append(parts, inactive.Render(" "+label+" "))
		}
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color("63")).Render("区域: ") + strings.Join(parts, " ")
}

func (m tuiModel) modelColumnWidths() (int, int) {
	idWidth, creditWidth := 12, lipgloss.Width("积分倍率")
	for _, option := range m.models {
		if width := lipgloss.Width(option.ID); width > idWidth {
			idWidth = width
		}
		if width := lipgloss.Width(option.Credits); width > creditWidth {
			creditWidth = width
		}
	}
	return idWidth, creditWidth
}

func (m tuiModel) View() string {
	if m.stage == "loading" {
		return m.loadingView("正在发现可用模型…")
	}
	if m.stage == "query" {
		step := m.progress
		if step < 1 {
			step = 1
		}
		return m.loadingView(fmt.Sprintf("正在查询第 %d/%d 个账号…", step, m.total))
	}
	if m.stage == "result" {
		titleText := "查询结果"
		if m.force {
			titleText += "  [强制真实请求]"
		}
		title := lipgloss.NewStyle().Foreground(lipgloss.Color("63")).Bold(true).
			Render(titleText)
		model := lipgloss.NewStyle().Foreground(lipgloss.Color("86")).Render("模型: " + m.selected)
		separator := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).
			Render("──────────────────────────────────────────────────")
		lines := ""
		if len(m.results) == 0 {
			lines = lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render("  没有匹配的账号") + "\n"
		}
		for _, result := range m.results {
			name := lipgloss.NewStyle().Width(16).Render(result.Name)
			lines += name + result.Info + "\n"
		}
		footer := lipgloss.NewStyle().Foreground(lipgloss.Color("245")).
			Render("Enter 返回上一级 · q 退出")
		content := title + "\n" + model + "\n" + separator + "\n" + lines + separator + "\n" + footer
		return m.box().Render(content)
	}

	titleText := "WorkBuddy 模型选择"
	if m.force {
		titleText += "  [强制真实请求]"
	}
	title := lipgloss.NewStyle().Foreground(lipgloss.Color("63")).Bold(true).
		Render(titleText)
	searchHint := "按 / 搜索"
	if m.searchMode {
		searchHint = m.input.View()
	}
	tabBar := m.renderTabs()
	inputView := lipgloss.NewStyle().Foreground(lipgloss.Color("86")).Render("搜索: ") + searchHint
	separator := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).
		Render("──────────────────────────────────────────────────")

	maxItems := m.height - 11
	if maxItems > 15 {
		maxItems = 15
	}
	if maxItems < 5 {
		maxItems = 5
	}
	start := 0
	if m.cursor >= maxItems {
		start = m.cursor - maxItems + 1
	}
	end := start + maxItems
	if end > len(m.filtered) {
		end = len(m.filtered)
	}
	idWidth, creditWidth := m.modelColumnWidths()
	headerStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Bold(true)
	lines := "    " +
		headerStyle.Width(idWidth).Render("模型 ID") + "  " +
		headerStyle.Width(creditWidth).Render("积分倍率") + "\n"
	for i := start; i < end; i++ {
		item := m.filtered[i]
		idCell := lipgloss.NewStyle().Width(idWidth).Render(item.ID)
		creditCell := lipgloss.NewStyle().Width(creditWidth).Render(item.Credits)
		star := "  "
		if m.pinned[modelKey(item)] {
			star = "★ "
		}
		if i == m.cursor {
			style := lipgloss.NewStyle().Foreground(lipgloss.Color("86")).Bold(true)
			lines += style.Render("❯ "+star+idCell+"  "+creditCell) + "\n"
		} else {
			lines += lipgloss.NewStyle().Foreground(lipgloss.Color("252")).Render("  "+star+idCell+"  "+creditCell) + "\n"
		}
	}
	if len(m.filtered) == 0 {
		lines = lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render("  （无匹配模型）") + "\n"
	}

	footer := lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Render(
		fmt.Sprintf("Tab 切换区域 · ↑/↓ 或 j/k 移动 · / 搜索 · p 置顶 · f 强制请求 · Enter 确认 · q 退出 · 共 %d 个模型", len(m.filtered)))

	content := title + "\n" + tabBar + "\n" + inputView + "\n" + separator + "\n" + lines + separator + "\n" + footer
	return m.box().Render(content)
}

func isTerminal(fd uintptr) bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func runModelTUI(accounts []account, limit int, filterName string, force bool, realmFilter string) error {
	if !isTerminal(os.Stdin.Fd()) {
		return errors.New("TUI 需要终端；脚本中请使用 --models")
	}
	program := tea.NewProgram(newTUIModel(accounts, limit, filterName, force, realmFilter), tea.WithAltScreen())
	_, err := program.Run()
	return err
}
