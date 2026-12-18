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

type tuiModel struct {
	accounts   []account
	spinner    spinner.Model
	input      textinput.Model
	models     []string
	filtered   []string
	cursor     int
	loading    bool
	width      int
	height     int
	selected   string
	limit      int
	searchMode bool
}

func newTUIModel(accounts []account, limit int) tuiModel {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))
	input := textinput.New()
	input.Placeholder = "输入关键字过滤模型…"
	input.CharLimit = 64
	input.Width = 32
	return tuiModel{
		accounts: accounts,
		spinner:  s,
		input:    input,
		loading:  true,
		width:    80,
		height:   24,
		limit:    limit,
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
		m.loading = false
		m.models = msg.models
		if m.limit > 0 && len(m.models) > m.limit {
			m.models = m.models[:m.limit]
		}
		m.applyFilter()
		return m, nil

	case tea.KeyMsg:
		if m.searchMode {
			switch msg.String() {
			case "esc":
				m.searchMode = false
				m.input.Blur()
				return m, nil
			case "enter":
				if len(m.filtered) > 0 {
					m.selected = m.filtered[m.cursor]
					return m, tea.Quit
				}
			}
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			m.applyFilter()
			return m, cmd
		}
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "/":
			m.searchMode = true
			return m, m.input.Focus()
		case "enter":
			if !m.loading && len(m.filtered) > 0 {
				m.selected = m.filtered[m.cursor]
				return m, tea.Quit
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
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	}

	if !m.loading {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		was := ""
		_ = was
		m.applyFilter()
		return m, cmd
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

func (m tuiModel) View() string {
	if m.loading {
		content := lipgloss.NewStyle().
			Foreground(lipgloss.Color("86")).
			Bold(true).
			Render(m.spinner.View() + " 正在发现可用模型…")
		return lipgloss.PlaceHorizontal(m.width, lipgloss.Center, content)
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

func selectModelTUI(accounts []account, limit int) (string, error) {
	if !isTerminal(os.Stdin.Fd()) {
		return "", errors.New("TUI 需要终端；脚本中请使用 --models")
	}
	program := tea.NewProgram(newTUIModel(accounts, limit))
	final, err := program.Run()
	if err != nil {
		return "", err
	}
	model, ok := final.(tuiModel)
	if !ok || model.selected == "" {
		return "", errors.New("已取消")
	}
	return model.selected, nil
}
