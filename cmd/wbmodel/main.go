// Command wbmodel checks model 429 reset times for one or more models, across all accounts.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	defaultEndpoint = "https://copilot.tencent.com"
	chatPath        = "/v2/chat/completions"
	refreshPath     = "/v2/plugin/auth/token/refresh"
	requestTimeout  = 20 * time.Second
)

type state struct {
	UID              string `json:"uid"`
	AccessToken      string `json:"accessToken"`
	RefreshToken     string `json:"refreshToken"`
	AccessExpiresAt  int64  `json:"accessExpiresAt,omitempty"`
	RefreshExpiresAt int64  `json:"refreshExpiresAt,omitempty"`
	Domain           string `json:"domain,omitempty"`
	Endpoint         string `json:"endpoint,omitempty"`
}

type account struct {
	Name  string `json:"name"`
	State state  `json:"state"`
}

func main() {
	store := flag.String("store", "", "账本路径（默认 ~/.config/workbuddy-daily-sign/accounts.json）")
	models := flag.String("models", "", "逗号分隔的模型名；留空则自动从接口发现")
	listModels := flag.Bool("list-models", false, "只列出各账号可用模型，不查重置时间")
	limit := flag.Int("limit", 12, "自动发现时每个账号最多检查几个模型（0=不限）")
	filter := flag.String("name", "", "只查指定账号")
	asJSON := flag.Bool("json", false, "输出 JSON")
	flag.Parse()

	if err := run(*store, *models, *filter, *asJSON, *listModels, *limit); err != nil {
		fmt.Fprintln(os.Stderr, "wbmodel:", err)
		os.Exit(1)
	}
}

func run(storeFlag, modelsFlag, filter string, asJSON, listModels bool, limit int) error {
	explicit := []string{}
	for _, item := range strings.Split(modelsFlag, ",") {
		if name := strings.TrimSpace(item); name != "" {
			explicit = append(explicit, name)
		}
	}

	path, fromEnv, err := resolveStore(storeFlag)
	if err != nil {
		return err
	}
	accounts, fromEnv, err := loadAccounts(path, fromEnv)
	if err != nil {
		return err
	}
	if len(accounts) == 0 {
		return errors.New("账本里没有账号")
	}

	cache := loadResetCache()
	type pair struct {
		Name  string `json:"name"`
		Model string `json:"model"`
		Info  string `json:"info"`
	}
	pairs := make([]pair, 0, len(accounts)*12)
	changed := false
	for i := range accounts {
		acc := &accounts[i]
		if filter != "" && acc.Name != filter {
			continue
		}
		st := &acc.State
		if st.Endpoint == "" {
			st.Endpoint = defaultEndpoint
		}
		if needsRefresh(st) && st.RefreshToken != "" {
			if err := refresh(st); err == nil {
				changed = true
			}
		}
		modelList := explicit
		if len(modelList) == 0 || listModels {
			discovered, err := discoverModels(st)
			if err != nil {
				modelList = []string{"发现失败：" + err.Error()}
			} else {
				modelList = discovered
				if limit > 0 && len(modelList) > limit && !listModels {
					modelList = modelList[:limit]
				}
			}
		}
		if listModels {
			fmt.Printf("%s: %s\n", acc.Name, strings.Join(modelList, ", "))
			continue
		}
		for _, model := range modelList {
			info := checkModelReset(st, model, cache)
			pairs = append(pairs, pair{Name: acc.Name, Model: model, Info: info})
		}
	}
	if changed && !fromEnv && path != "" {
		_ = saveAccounts(path, accounts)
	}
	saveResetCache(cache)
	if listModels {
		return nil
	}

	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(pairs)
	}
	fmt.Printf("查询时间：%s\n\n", time.Now().Format("2006-01-02 15:04:05 MST"))
	rows := make([][]string, 0, len(pairs))
	for _, p := range pairs {
		rows = append(rows, []string{p.Name, p.Model, p.Info})
	}
	printTable([]string{"账号", "模型", "状态"}, rows, []bool{false, false, false})
	return nil
}

func resolveStore(explicit string) (string, bool, error) {
	if explicit != "" {
		return expandHome(explicit), false, nil
	}
	if envPath := os.Getenv("WORKBUDDY_ACCOUNTS_FILE"); envPath != "" {
		return expandHome(envPath), false, nil
	}
	home, err := os.UserHomeDir()
	if err == nil {
		configPath := filepath.Join(home, ".config", "workbuddy-daily-sign", "accounts.json")
		if _, statErr := os.Stat(configPath); statErr == nil {
			return configPath, false, nil
		}
	}
	return "accounts.json", false, nil
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(path, "~"), "/"))
		}
	}
	return path
}

func loadAccounts(path string, fromEnv bool) ([]account, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, false, err
		}
		if envJSON := os.Getenv("WORKBUDDY_ACCOUNTS"); envJSON != "" {
			raw = []byte(envJSON)
			fromEnv = true
		} else {
			return nil, false, fmt.Errorf("找不到账本 %s", path)
		}
	}
	var accounts []account
	if err := json.Unmarshal(raw, &accounts); err != nil {
		return nil, fromEnv, fmt.Errorf("账本不是合法 JSON 数组：%w", err)
	}
	return accounts, fromEnv, nil
}

func saveAccounts(path string, accounts []account) error {
	tmp := path + ".tmp"
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(file).Encode(accounts)
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return err
	}
	if err := os.Chmod(tmp, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func get(url string, h http.Header) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header = h
	client := &http.Client{Timeout: requestTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body, err
}

func discoverModels(st *state) ([]string, error) {
	h := headers(st)
	h.Set("User-Agent", "WorkBuddy/5.13.1")
	for _, path := range []string{"/v2/enterprises/personal/models", "/v3/config"} {
		code, body, err := get(st.Endpoint+path, h)
		if err != nil || code != http.StatusOK {
			continue
		}
		var cfg struct {
			Data struct {
				Models []struct {
					ID string `json:"id"`
				} `json:"models"`
				Agents []struct {
					Name   string   `json:"name"`
					Models []string `json:"models"`
				} `json:"agents"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &cfg); err != nil {
			continue
		}
		seen := map[string]bool{}
		models := []string{}
		for _, item := range cfg.Data.Models {
			id := strings.TrimSpace(item.ID)
			if id == "" || id == "auto" || seen[id] {
				continue
			}
			seen[id] = true
			models = append(models, id)
		}
		if len(models) == 0 {
			for _, agent := range cfg.Data.Agents {
				if agent.Name != "cli" && agent.Name != "craft" {
					continue
				}
				for _, id := range agent.Models {
					id = strings.TrimSpace(id)
					if id == "" || id == "auto" || seen[id] {
						continue
					}
					seen[id] = true
					models = append(models, id)
				}
			}
		}
		if len(models) > 0 {
			return models, nil
		}
	}
	return nil, errors.New("接口未返回模型列表")
}

func needsRefresh(st *state) bool {
	return st.AccessExpiresAt > 0 && time.Now().Unix() >= st.AccessExpiresAt-120
}

func headers(st *state) http.Header {
	h := http.Header{}
	h.Set("Accept", "application/json")
	h.Set("Content-Type", "application/json")
	h.Set("User-Agent", "WorkBuddy")
	if st.AccessToken != "" {
		h.Set("Authorization", "Bearer "+st.AccessToken)
	}
	if st.Domain != "" {
		h.Set("X-Domain", st.Domain)
	}
	return h
}

func post(url string, h http.Header, payload []byte) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, err
	}
	req.Header = h
	client := &http.Client{Timeout: requestTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode, body, err
}

func refresh(st *state) error {
	if st.RefreshToken == "" {
		return errors.New("没有 refreshToken")
	}
	h := headers(st)
	h.Set("X-Refresh-Token", st.RefreshToken)
	h.Set("X-Auth-Refresh-Source", "plugin")
	h.Del("Authorization")
	code, body, err := post(st.Endpoint+refreshPath, h, []byte("{}"))
	if err != nil || code != 200 {
		return errors.New("续期失败")
	}
	var raw struct {
		Data struct {
			AccessToken      string `json:"accessToken"`
			RefreshToken     string `json:"refreshToken"`
			ExpiresIn        int64  `json:"expiresIn"`
			RefreshExpiresIn int64  `json:"refreshExpiresIn"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return err
	}
	if raw.Data.AccessToken == "" {
		return errors.New("续期响应没有 accessToken")
	}
	now := time.Now().Unix()
	st.AccessToken = raw.Data.AccessToken
	if raw.Data.RefreshToken != "" {
		st.RefreshToken = raw.Data.RefreshToken
	}
	if raw.Data.ExpiresIn > 0 {
		st.AccessExpiresAt = now + raw.Data.ExpiresIn
	}
	if raw.Data.RefreshExpiresIn > 0 {
		st.RefreshExpiresAt = now + raw.Data.RefreshExpiresIn
	}
	return nil
}

func resetCachePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "model-reset.json"
	}
	return filepath.Join(home, ".config", "workbuddy-daily-sign", "model-reset.json")
}

func loadResetCache() map[string]int64 {
	result := map[string]int64{}
	raw, err := os.ReadFile(resetCachePath())
	if err == nil {
		_ = json.Unmarshal(raw, &result)
	}
	return result
}

func saveResetCache(cache map[string]int64) {
	raw, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return
	}
	path := resetCachePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err == nil {
		_ = os.Rename(tmp, path)
	}
}

func checkModelReset(st *state, model string, cache map[string]int64) string {
	// 国际版聊天接口有官方客户端渠道校验，脚本请求会被 400 request illegal 拒绝
	if strings.Contains(st.Domain, ".ai") || strings.Contains(st.Endpoint, ".ai") {
		return "国际版暂不支持（渠道校验）"
	}
	payload, err := json.Marshal(map[string]interface{}{
		"model":      model,
		"messages":   []map[string]string{{"role": "user", "content": "hi"}},
		"max_tokens": 1,
		"stream":     true,
	})
	if err != nil {
		return "请求构造失败"
	}
	h := headers(st)
	h.Set("Accept", "text/event-stream")
	req, err := http.NewRequest(http.MethodPost, st.Endpoint+chatPath, bytes.NewReader(payload))
	if err != nil {
		return "请求构造失败"
	}
	req.Header = h
	client := &http.Client{Timeout: requestTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return "网络错误：" + err.Error()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	key := st.UID + "|" + model
	if resp.StatusCode == http.StatusTooManyRequests {
		reset := parseResetTime(body)
		if reset.IsZero() {
			return "已限流（未返回重置时间）"
		}
		cache[key] = reset.Unix()
		return "已限流，重置 " + reset.Local().Format("01-02 15:04") + "（剩 " + durationLeft(reset) + "）"
	}
	if resp.StatusCode == http.StatusOK {
		return "可用"
	}
	var failure struct {
		Msg string `json:"msg"`
	}
	_ = json.Unmarshal(body, &failure)
	if failure.Msg != "" {
		return fmt.Sprintf("跳过（HTTP %d: %s）", resp.StatusCode, failure.Msg)
	}
	return fmt.Sprintf("HTTP %d", resp.StatusCode)
}

func parseResetTime(body []byte) time.Time {
	var obj map[string]interface{}
	if json.Unmarshal(body, &obj) == nil {
		for _, key := range []string{"resetTime", "reset_time", "resetAt"} {
			if value, ok := obj[key]; ok {
				if parsed := toResetTime(value); !parsed.IsZero() {
					return parsed
				}
			}
		}
		if data, ok := obj["data"].(map[string]interface{}); ok {
			for _, key := range []string{"resetTime", "reset_time", "resetAt"} {
				if value, ok := data[key]; ok {
					if parsed := toResetTime(value); !parsed.IsZero() {
						return parsed
					}
				}
			}
		}
	}
	text := string(body)
	for _, key := range []string{"resetTime", "reset_time"} {
		index := strings.Index(text, key)
		if index < 0 {
			continue
		}
		fragment := text[index:]
		if colon := strings.Index(fragment, ":"); colon >= 0 {
			fragment = strings.TrimSpace(fragment[colon+1:])
			if end := strings.IndexAny(fragment, ",}<"); end > 0 {
				fragment = fragment[:end]
			}
			fragment = strings.Trim(fragment, "\" ")
			if number, err := strconv.ParseInt(fragment, 10, 64); err == nil {
				return epochToTime(number)
			}
		}
	}
	return time.Time{}
}

func toResetTime(value interface{}) time.Time {
	switch v := value.(type) {
	case float64:
		return epochToTime(int64(v))
	case string:
		if number, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return epochToTime(number)
		}
		for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05"} {
			if parsed, err := time.Parse(layout, strings.TrimSpace(v)); err == nil {
				return parsed
			}
		}
	}
	return time.Time{}
}

func epochToTime(number int64) time.Time {
	if number > 1e12 {
		return time.UnixMilli(number)
	}
	return time.Unix(number, 0)
}

func durationLeft(target time.Time) string {
	left := time.Until(target)
	if left <= 0 {
		return "已过期"
	}
	if left < time.Hour {
		return fmt.Sprintf("%d 分钟", int(left.Minutes()))
	}
	return fmt.Sprintf("%.1f 小时", left.Hours())
}

func displayWidth(text string) int {
	width := 0
	for _, r := range text {
		if r > 0x7f {
			width += 2
		} else {
			width++
		}
	}
	return width
}

func printTable(headers []string, rows [][]string, right []bool) {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = displayWidth(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) && displayWidth(cell) > widths[i] {
				widths[i] = displayWidth(cell)
			}
		}
	}
	writeRow := func(cells []string) {
		var line strings.Builder
		for i, cell := range cells {
			pad := widths[i] - displayWidth(cell)
			if i < len(right) && right[i] {
				line.WriteString(strings.Repeat(" ", pad))
				line.WriteString(cell)
			} else {
				line.WriteString(cell)
				line.WriteString(strings.Repeat(" ", pad))
			}
			if i < len(cells)-1 {
				line.WriteString("  ")
			}
		}
		fmt.Println(strings.TrimRight(line.String(), " "))
	}
	writeRow(headers)
	for _, row := range rows {
		writeRow(row)
	}
}
