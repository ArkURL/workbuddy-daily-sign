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

func tuiWidth(text string) int {
	width := 0
	for _, r := range text {
		switch {
		case r >= 0x4e00 && r <= 0x9fff, // CJK 统一汉字
			r >= 0x3000 && r <= 0x303f, // CJK 标点
			r >= 0xff00 && r <= 0xffef: // 全角字符
			width += 2
		default:
			width++
		}
	}
	return width
}

func tuiTruncate(text string, limit int) string {
	if tuiWidth(text) <= limit {
		return text
	}
	runes := []rune(text)
	out := ""
	for _, r := range runes {
		if tuiWidth(out+string(r)) > limit-1 {
			break
		}
		out += string(r)
	}
	return out + "…"
}

func tuiLine(content string, inner int) string {
	content = tuiTruncate(content, inner)
	return "│" + content + strings.Repeat(" ", inner-tuiWidth(content)) + "│"
}

func renderTUI(matches []string, cursor int, query string, total int) {
	const inner = 54
	fmt.Print("\x1b[H\x1b[2J")
	title := "─ WorkBuddy 模型选择 "
	fmt.Println("\x1b[1;36m╭" + title + strings.Repeat("─", inner-tuiWidth(title)) + "╮\x1b[0m")
	fmt.Println("\x1b[36m" + tuiLine(" 搜索: "+query+"█", inner) + "\x1b[0m")
	separator := "├" + strings.Repeat("─", inner) + "┤"
	fmt.Println("\x1b[36m" + separator + "\x1b[0m")

	start := 0
	if cursor > 12 {
		start = cursor - 12
	}
	end := start + 15
	if end > len(matches) {
		end = len(matches)
	}
	for i := start; i < end; i++ {
		line := tuiLine("   "+matches[i], inner)
		if i == cursor {
			line = tuiLine(" ❯ "+matches[i], inner)
			fmt.Println("\x1b[1;36m" + line + "\x1b[0m")
		} else {
			fmt.Println(line)
		}
	}
	if len(matches) == 0 {
		fmt.Println(tuiLine("   （无匹配模型）", inner))
	}

	fmt.Println("\x1b[36m" + separator + "\x1b[0m")
	fmt.Println(tuiLine(" ↑/↓ 或 j/k 移动 · Enter 确认 · q 退出", inner))
	fmt.Println(tuiLine(fmt.Sprintf(" 输入关键字过滤 · 共 %d 个模型", total), inner))
	fmt.Println("\x1b[1;36m╰" + strings.Repeat("─", inner) + "╯\x1b[0m")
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
