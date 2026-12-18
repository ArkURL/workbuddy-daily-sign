package main

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	logResetRE     = regexp.MustCompile("(?:(?:will\\s+)?reset at|将在)\\s*(\\d{4}-\\d{2}-\\d{2}[ T]\\d{2}:\\d{2}:\\d{2})\\s*(?:UTC\\+8|\\+08:00)")
	logModelRE     = regexp.MustCompile("sessionId=([0-9a-f][0-9a-f-]{35}),\\s*resolved model=([\\w.\\-]+)")
	logSessionRE   = regexp.MustCompile("\\(([0-9a-f]{16,})/([0-9a-f-]{36})\\)")
	logUIDRE       = regexp.MustCompile("uid=([0-9a-f][0-9a-f-]{35})")
	logLineTimeRE  = regexp.MustCompile("^\\[(\\d{2})/(\\d{2})/(\\d{4}),\\s*(\\d{1,2}):(\\d{2}):(\\d{2})\\s*(AM|PM)")
	logQuotaMarker = []string{"usage exceeds frequency limit", "超出频率限制"}
)

const logResetTTL = 24 * time.Hour

func logRoots() []string {
	roots := []string{}
	if env := os.Getenv("WORKBUDDY_LOG_DIRS"); env != "" {
		for _, item := range strings.Split(env, ":") {
			if item = strings.TrimSpace(item); item != "" {
				roots = append(roots, item)
			}
		}
	}
	home, err := os.UserHomeDir()
	if err == nil {
		roots = append(roots, filepath.Join(home, ".codebuddy", "logs"))
		// 通用扫描：任何 HOME 目录下的 .codebuddy/logs，以及 CI 专用 HOME
		for _, pattern := range []string{
			filepath.Join(home, "*", ".codebuddy", "logs"),
			filepath.Join(home, ".codebuddy-ci", "*", ".codebuddy", "logs"),
		} {
			extra, _ := filepath.Glob(pattern)
			roots = append(roots, extra...)
		}
	}
	return roots
}

func parseLogLineTime(line string) time.Time {
	match := logLineTimeRE.FindStringSubmatch(line)
	if len(match) != 8 {
		return time.Time{}
	}
	month, day, year := atoi(match[1]), atoi(match[2]), atoi(match[3])
	hour, minute, second := atoi(match[4]), atoi(match[5]), atoi(match[6])
	if match[6] == "PM" && hour < 12 {
		hour += 12
	} else if match[6] == "AM" && hour == 12 {
		hour = 0
	}
	return time.Date(year, time.Month(month), day, hour, minute, second, 0,
		time.FixedZone("UTC+8", 8*60*60))
}

func atoi(text string) int {
	value := 0
	for _, r := range text {
		if r < '0' || r > '9' {
			return 0
		}
		value = value*10 + int(r-'0')
	}
	return value
}

func scanLogFile(path, uid, model string) (time.Time, time.Time, bool) {
	file, err := os.Open(path)
	if err != nil {
		return time.Time{}, time.Time{}, false
	}
	defer file.Close()

	lines := []string{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}

	sessionModels := map[string]string{}
	fileUID := ""
	for _, line := range lines {
		if match := logModelRE.FindStringSubmatch(line); len(match) == 3 {
			sessionModels[match[1]] = match[2]
		}
		if match := logUIDRE.FindStringSubmatch(line); len(match) == 2 {
			fileUID = match[1]
		}
	}

	for _, line := range lines {
		quota := false
		for _, marker := range logQuotaMarker {
			if strings.Contains(line, marker) {
				quota = true
				break
			}
		}
		if !quota {
			continue
		}
		resetMatch := logResetRE.FindStringSubmatch(line)
		if len(resetMatch) != 2 {
			continue
		}
		reset, err := time.ParseInLocation("2006-01-02 15:04:05", resetMatch[1],
			time.FixedZone("UTC+8", 8*60*60))
		if err != nil {
			continue
		}
		session := ""
		if match := logSessionRE.FindStringSubmatch(line); len(match) == 3 {
			session = match[2]
		}
		if sessionModels[session] != model {
			continue
		}
		if uid != "" && fileUID != "" && fileUID != uid {
			continue
		}
		return reset, parseLogLineTime(line), true
	}
	return time.Time{}, time.Time{}, false
}

func logResetInfo(uid, model string, force bool) (string, bool) {
	if force {
		return "", false
	}
	reset, ok := findLogReset(uid, model)
	if !ok {
		return "", false
	}
	return "已限流，重置 " + reset.Local().Format("01-02 15:04") +
		"（日志，剩 " + durationLeft(reset) + "）", true
}

func findLogReset(uid, model string) (time.Time, bool) {
	now := time.Now()
	cutoff := now.Add(-logResetTTL)
	for _, root := range logRoots() {
		dirs, err := filepath.Glob(filepath.Join(root, "20??-??-??"))
		if err != nil {
			continue
		}
		sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
		for _, dir := range dirs {
			files, err := filepath.Glob(filepath.Join(dir, "*.log"))
			if err != nil {
				continue
			}
			for _, file := range files {
				reset, at, ok := scanLogFile(file, uid, model)
				if !ok || at.Before(cutoff) || !reset.After(now) {
					continue
				}
				return reset, true
			}
		}
	}
	return time.Time{}, false
}
