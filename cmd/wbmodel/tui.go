package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type modelsLoadedMsg struct {
	models []string
}

type queryDoneMsg struct {
	results []queryResult
}

type queryResult struct {
	Name string
	Info string
}

type tuiModel struct {
	accounts   []account
	spinner    spinner.Model
	input      textinput.Model
	models     []string
	filtered   []string
	cursor     int
	stage      string
	width      int
	height     int
	selected   string
	limit      int
	searchMode bool
	filterName string
	cache      map[string]int64
	results    []queryResult
}

func newTUIModel(accounts []account, limit int, filterName string) tuiModel {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))
	input := textinput.New()
	input.Placeholder = "输入关键字过滤模型…"
	input.CharLimit = 64
	input.Width = 32
	return tuiModel{
		accounts:   accounts,
		spinner:    s,
		input:      input,
		stage:      "loading",
		width:      80,
		height:     24,
		limit:      limit,
		filterName: filterName,
		cache:      loadResetCache(),
	}
}

func (m tuiModel) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, m.loadModels)
}

func (m tuiModel) loadModels() tea.Msg {
	return modelsLoadedMsg{models: discoverAllModels(m.accounts)}
}

func (m *tuiModel) applyFilter() {
	needle := m.input.Value()
	m.filtered = nil
	for _, model := range m.models {
		if needle == "" || containsFold(model, needle) {
			m.filtered = append(m.filtered, model)
		}
	}
	m.cursor = 0
}

func (m tuiModel) runQueries() tea.Msg {
	results := []queryResult{}
	for i := range m.accounts {
		acc := &m.accounts[i]
		if m.filterName != "" && acc.Name != m.filterName {
			continue
		}
		st := &acc.State
		if st.Endpoint == "" {
			st.Endpoint = defaultEndpoint
		}
		if needsRefresh(st) && st.RefreshToken != "" {
			_ = refresh(st)
		}
		info := checkModelReset(st, m.selected, m.cache)
		results = append(results, queryResult{Name: acc.Name, Info: info})
	}
	saveResetCache(m.cache)
	return queryDoneMsg{results: results}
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
			m.models = msg.models
			if m.limit > 0 && len(m.models) > m.limit {
				m.models = m.models[:m.limit]
			}
			m.applyFilter()
		}
		return m, nil

	case queryDoneMsg:
		m.stage = "result"
		m.results = msg.results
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
				return m, tea.Quit
			}
			return m, nil
		}
		if m.stage != "select" {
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
					m.selected = m.filtered[m.cursor]
					m.stage = "query"
					return m, m.runQueries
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
		case "enter":
			if len(m.filtered) > 0 {
				m.selected = m.filtered[m.cursor]
				m.stage = "query"
				return m, m.runQueries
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

func (m tuiModel) View() string {
	if m.stage == "loading" {
		return m.loadingView("正在发现可用模型…")
	}
	if m.stage == "query" {
		return m.loadingView(fmt.Sprintf("正在查询 %d 个账号…", len(m.results)+1))
	}
	if m.stage == "result" {
		title := lipgloss.NewStyle().Foreground(lipgloss.Color("63")).Bold(true).
			Render("查询结果")
		model := lipgloss.NewStyle().Foreground(lipgloss.Color("86")).Render("模型: " + m.selected)
		separator := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).
			Render("──────────────────────────────────────────────────")
		lines := ""
		for _, result := range m.results {
			name := lipgloss.NewStyle().Width(16).Render(result.Name)
			lines += name + result.Info + "\n"
		}
		footer := lipgloss.NewStyle().Foreground(lipgloss.Color("245")).
			Render("Enter 或 q 退出")
		content := title + "\n" + model + "\n" + separator + "\n" + lines + separator + "\n" + footer
		return m.box().Render(content)
	}

	title := lipgloss.NewStyle().Foreground(lipgloss.Color("63")).Bold(true).
		Render("WorkBuddy 模型选择")
	searchHint := "按 / 搜索"
	if m.searchMode {
		searchHint = m.input.View()
	}
	inputView := lipgloss.NewStyle().Foreground(lipgloss.Color("86")).Render("搜索: ") + searchHint
	separator := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).
		Render("──────────────────────────────────────────────────")

	maxItems := m.height - 9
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
	lines := ""
	for i := start; i < end; i++ {
		item := m.filtered[i]
		if i == m.cursor {
			style := lipgloss.NewStyle().Foreground(lipgloss.Color("86")).Bold(true)
			lines += style.Render("❯ "+item) + "\n"
		} else {
			lines += lipgloss.NewStyle().Foreground(lipgloss.Color("252")).Render("  "+item) + "\n"
		}
	}
	if len(m.filtered) == 0 {
		lines = lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render("  （无匹配模型）") + "\n"
	}

	footer := lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Render(
		fmt.Sprintf("↑/↓ 或 j/k 移动 · / 搜索 · Enter 确认 · q 退出 · 共 %d 个模型", len(m.filtered)))

	content := title + "\n" + inputView + "\n" + separator + "\n" + lines + separator + "\n" + footer
	return m.box().Render(content)
}

func isTerminal(fd uintptr) bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func runModelTUI(accounts []account, limit int, filterName string) error {
	if !isTerminal(os.Stdin.Fd()) {
		return errors.New("TUI 需要终端；脚本中请使用 --models")
	}
	program := tea.NewProgram(newTUIModel(accounts, limit, filterName))
	_, err := program.Run()
	return err
}
