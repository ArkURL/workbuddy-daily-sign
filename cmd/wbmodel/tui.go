package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

func isTerminal(fd uintptr) bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func filterModelsTUI(models []string, query string) []string {
	if query == "" {
		return models
	}
	needle := strings.ToLower(query)
	matched := []string{}
	for _, model := range models {
		if strings.Contains(strings.ToLower(model), needle) {
			matched = append(matched, model)
		}
	}
	return matched
}

func readKey() (string, error) {
	buf := make([]byte, 1)
	n, err := os.Stdin.Read(buf)
	if err != nil || n == 0 {
		return "", err
	}
	if buf[0] == 0x1b {
		seq := make([]byte, 2)
		n2, _ := os.Stdin.Read(seq)
		if n2 == 2 && seq[0] == '[' {
			if seq[1] == 'A' {
				return "up", nil
			}
			if seq[1] == 'B' {
				return "down", nil
			}
		}
		return "esc", nil
	}
	return string(buf[0]), nil
}

func renderTUI(matches []string, cursor int, query string, total int) {
	fmt.Print("\x1b[H\x1b[2J")
	fmt.Println("\x1b[1;36m╭─ WorkBuddy 模型选择 ───────────────────────────────╮\x1b[0m")
	fmt.Printf("\x1b[36m│\x1b[0m 搜索: %s\x1b[36m█\x1b[0m\n", query)
	fmt.Println("\x1b[36m├" + strings.Repeat("─", 52) + "┤\x1b[0m")
	start := 0
	if cursor > 12 {
		start = cursor - 12
	}
	end := start + 15
	if end > len(matches) {
		end = len(matches)
	}
	for i := start; i < end; i++ {
		if i == cursor {
			fmt.Printf("\x1b[1;36m❯ \x1b[0m\x1b[1;36m%s\x1b[0m\n", matches[i])
		} else {
			fmt.Printf("  %s\n", matches[i])
		}
	}
	if len(matches) == 0 {
		fmt.Println("  （无匹配模型）")
	}
	fmt.Println("\x1b[36m├" + strings.Repeat("─", 52) + "┤\x1b[0m")
	fmt.Printf("\x1b[90m  ↑/↓ 或 j/k 移动 · Enter 确认 · 输入过滤 · q 退出 · 共 %d 个模型\x1b[0m\n", total)
	fmt.Println("\x1b[1;36m╰──────────────────────────────────────────────────╯\x1b[0m")
}

func selectModelTUI(models []string) (string, error) {
	if !isTerminal(os.Stdin.Fd()) {
		return "", errors.New("TUI 需要终端；脚本中请使用 --models")
	}
	restore, err := makeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return "", err
	}
	defer restore()
	fmt.Print("\x1b[?25l")
	defer fmt.Print("\x1b[?25h\x1b[0m")

	query := ""
	cursor := 0
	for {
		matches := filterModelsTUI(models, query)
		if cursor >= len(matches) {
			cursor = len(matches) - 1
		}
		if cursor < 0 {
			cursor = 0
		}
		renderTUI(matches, cursor, query, len(models))
		key, err := readKey()
		if err != nil {
			return "", err
		}
		switch key {
		case "q", "\x03", "esc":
			return "", errors.New("已取消")
		case "\r", "\n":
			if len(matches) > 0 {
				return matches[cursor], nil
			}
		case "up", "k":
			cursor--
		case "down", "j":
			cursor++
		case "\x7f", "\b":
			if len(query) > 0 {
				query = query[:len(query)-1]
			}
			cursor = 0
		default:
			if len(key) == 1 && key[0] >= 32 && key[0] <= 126 {
				query += key
				cursor = 0
			}
		}
	}
}
