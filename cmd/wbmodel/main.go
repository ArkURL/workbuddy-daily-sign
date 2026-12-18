// Command wbmodel checks model 429 reset times for one or more models, across all accounts.
package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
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
	models := flag.String("models", "", "逗号分隔的模型名；留空则列出模型并交互式选择一个")
	listModels := flag.Bool("list-models", false, "只列出各账号可用模型，不查重置时间")
	limit := flag.Int("limit", 0, "最多显示/查询几个模型（0=不限，默认不限）")
	filter := flag.String("name", "", "只查指定账号")
	asJSON := flag.Bool("json", false, "输出 JSON")
	force := flag.Bool("force", false, "忽略本地日志，强制发送真实请求")
	realm := flag.String("realm", "", "只查询指定区域账号：cn 或 intl")
	flag.Parse()

	if err := run(*store, *models, *filter, *realm, *asJSON, *listModels, *force, *limit); err != nil {
		fmt.Fprintln(os.Stderr, "wbmodel:", err)
		os.Exit(1)
	}
}

func run(storeFlag, modelsFlag, filter, realmFlag string, asJSON, listModels, force bool, limit int) error {
	realmFilter := strings.ToLower(strings.TrimSpace(realmFlag))
	if realmFilter != "" && realmFilter != "cn" && realmFilter != "intl" {
		return errors.New("--realm 只支持 cn 或 intl")
	}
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

	if listModels {
		targets := make([]account, 0, len(accounts))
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
			targets = append(targets, *acc)
		}
		if changed && !fromEnv && path != "" {
			_ = saveAccounts(path, accounts)
		}
		options := limitModelOptions(discoverAllModelOptions(targets), limit)
		if len(options) == 0 {
			return errors.New("没有从接口发现可用模型")
		}
		printModelOptions(options)
		return nil
	}

	if len(explicit) == 0 {
		if asJSON {
			return errors.New("--json 需要配合 --models 指定模型")
		}
		if isTerminal(os.Stdin.Fd()) {
			if err := runModelTUI(accounts, limit, filter, force, realmFilter); err != nil {
				return err
			}
			if !fromEnv && path != "" {
				_ = saveAccounts(path, accounts)
			}
			return nil
		}
		options := limitModelOptions(discoverAllModelOptions(accounts), limit)
		if len(options) == 0 {
			return errors.New("没有从接口发现可用模型，请用 --models 指定")
		}
		selected, err := promptSelect(options)
		if err != nil {
			return err
		}
		explicit = []string{selected.ID}
		if realmFilter == "" {
			realmFilter = selected.Realm
		}
	}

	modelRealms := map[string]string{}
	if realmFilter == "" && len(explicit) > 0 {
		for _, option := range discoverAllModelOptions(accounts) {
			if _, exists := modelRealms[option.ID]; !exists {
				modelRealms[option.ID] = option.Realm
			}
		}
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
		accountRealm := realmOf(st)
		for _, model := range explicit {
			if realmFilter != "" && accountRealm != realmFilter {
				continue
			}
			if realmFilter == "" {
				if modelRealm, ok := modelRealms[model]; ok && accountRealm != modelRealm {
					continue
				}
			}
			info := checkModelReset(st, model, cache, force)
			pairs = append(pairs, pair{Name: acc.Name, Model: model, Info: info})
		}
	}
	if changed && !fromEnv && path != "" {
		_ = saveAccounts(path, accounts)
	}
	saveResetCache(cache)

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

type modelOption struct {
	ID      string
	Credits string
	Realm   string
}

func realmOf(st *state) string {
	if strings.Contains(st.Domain, ".ai") || strings.Contains(st.Endpoint, ".ai") {
		return "intl"
	}
	return "cn"
}

func realmLabel(realm string) string {
	if realm == "intl" {
		return "国际版"
	}
	return "国内版"
}

func formatCredits(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "-"
	}
	text = strings.TrimSpace(strings.TrimSuffix(text, "credits"))
	if text == "" {
		return "-"
	}
	return text
}

func sortModelOptions(options []modelOption) {
	sort.SliceStable(options, func(i, j int) bool {
		return strings.ToLower(options[i].ID) < strings.ToLower(options[j].ID)
	})
}

func limitModelOptions(options []modelOption, limit int) []modelOption {
	if limit > 0 && len(options) > limit {
		return options[:limit]
	}
	return options
}

func discoverModelOptions(st *state) ([]modelOption, error) {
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
					ID      string `json:"id"`
					Credits string `json:"credits"`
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
		options := []modelOption{}
		for _, item := range cfg.Data.Models {
			id := strings.TrimSpace(item.ID)
			if id == "" || id == "auto" || seen[id] {
				continue
			}
			seen[id] = true
			options = append(options, modelOption{ID: id, Credits: formatCredits(item.Credits)})
		}
		if len(options) == 0 {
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
					options = append(options, modelOption{ID: id, Credits: "-"})
				}
			}
		}
		if len(options) > 0 {
			sortModelOptions(options)
			return options, nil
		}
	}
	return nil, errors.New("接口未返回模型列表")
}

func discoverAllModelOptions(accounts []account) []modelOption {
	discovered := map[string]bool{}
	byRealm := map[string][]modelOption{}
	for i := range accounts {
		st := accounts[i].State
		if st.Endpoint == "" {
			st.Endpoint = defaultEndpoint
		}
		realm := realmOf(&st)
		if discovered[realm] {
			continue
		}
		found, err := discoverModelOptions(&st)
		if err != nil || len(found) == 0 {
			continue
		}
		discovered[realm] = true
		for j := range found {
			found[j].Realm = realm
		}
		byRealm[realm] = found
		if len(discovered) == 2 {
			break
		}
	}
	result := append([]modelOption{}, byRealm["cn"]...)
	result = append(result, byRealm["intl"]...)
	return result
}

func printModelOptions(options []modelOption) {
	lastRealm := ""
	for _, option := range options {
		if option.Realm != lastRealm {
			if lastRealm != "" {
				fmt.Println()
			}
			fmt.Printf("[%s]\n", realmLabel(option.Realm))
			lastRealm = option.Realm
		}
		fmt.Printf("  %-36s %s\n", option.ID, option.Credits)
	}
}

func promptSelect(options []modelOption) (modelOption, error) {
	fmt.Fprintln(os.Stderr, "请选择要查询的模型：")
	lastRealm := ""
	for i, option := range options {
		if option.Realm != lastRealm {
			fmt.Fprintf(os.Stderr, "\n[%s]\n", realmLabel(option.Realm))
			lastRealm = option.Realm
		}
		fmt.Fprintf(os.Stderr, "%2d) %-36s %s\n", i+1, option.ID, option.Credits)
	}
	fmt.Fprint(os.Stderr, "输入序号或模型名：")
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && strings.TrimSpace(line) == "" {
		return modelOption{}, errors.New("无法读取选择")
	}
	choice := strings.TrimSpace(line)
	if number, err := strconv.Atoi(choice); err == nil && number >= 1 && number <= len(options) {
		return options[number-1], nil
	}
	for _, option := range options {
		if option.ID == choice {
			return option, nil
		}
	}
	return modelOption{}, fmt.Errorf("无效选择：%s", choice)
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

func randomHex(bytesCount int) string {
	buf := make([]byte, bytesCount)
	if _, err := rand.Read(buf); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(buf)
}

func intlHeaders(st *state) http.Header {
	h := http.Header{}
	trace := randomHex(16)
	span := randomHex(8)
	parent := randomHex(8)
	osName := "MacOS"
	arch := runtime.GOARCH
	if runtime.GOOS == "windows" {
		osName = "Windows"
	} else if runtime.GOOS == "linux" {
		osName = "Linux"
	}
	h.Set("Accept", "application/json")
	h.Set("Content-Type", "application/json")
	h.Set("User-Agent", "CLI/2.168.2 CodeBuddy/2.168.2")
	h.Set("X-User-Id", st.UID)
	h.Set("Authorization", "Bearer "+st.AccessToken)
	h.Set("X-Domain", "www.codebuddy.ai")
	h.Set("X-Agent-Intent", "craft")
	h.Set("X-Agent-Purpose", "conversation")
	h.Set("X-Agent-Runtime", "other")
	h.Set("X-Agent-Type", "main")
	h.Set("X-IDE-Type", "CLI")
	h.Set("X-IDE-Name", "CLI")
	h.Set("X-IDE-Version", "2.168.2")
	h.Set("X-Product", "SaaS")
	h.Set("X-Private-Data", "false")
	h.Set("X-Conversation-ID", randomHex(16))
	h.Set("X-Conversation-Request-ID", randomHex(16))
	h.Set("X-Root-Request-ID", randomHex(16))
	h.Set("X-Conversation-Message-ID", randomHex(16))
	h.Set("X-Request-ID", randomHex(16))
	h.Set("x-stainless-lang", "js")
	h.Set("x-stainless-package-version", "6.25.0")
	h.Set("x-stainless-os", osName)
	h.Set("x-stainless-arch", arch)
	h.Set("x-stainless-runtime", "node")
	h.Set("x-stainless-runtime-version", "v22.21.1")
	h.Set("x-stainless-retry-count", "0")
	h.Set("x-stainless-timeout", "1200")
	h.Set("X-Trace-ID", trace)
	h.Set("traceparent", "00-"+trace+"-"+span+"-01")
	h.Set("b3", trace+"-"+span+"-1-"+parent)
	h.Set("X-B3-TraceId", trace)
	h.Set("X-B3-SpanId", span)
	h.Set("X-B3-Sampled", "1")
	h.Set("X-B3-ParentSpanId", parent)
	return h
}

func doChatRequest(url string, payload []byte, h http.Header) (int, []byte, error) {
	client := &http.Client{Timeout: requestTimeout}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
		if err != nil {
			return 0, nil, err
		}
		req.Header = h
		resp, err := client.Do(req)
		if err == nil {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
			resp.Body.Close()
			return resp.StatusCode, body, readErr
		}
		lastErr = err
		time.Sleep(200 * time.Millisecond)
	}
	return 0, nil, lastErr
}

func checkModelReset(st *state, model string, cache map[string]int64, force bool) string {
	// 先复用本地客户端日志里的 429 重置记录；--force 或没有有效记录才发真实请求
	if info, ok := logResetInfo(st.UID, model, force); ok {
		return info
	}

	intl := strings.Contains(st.Domain, ".ai") || strings.Contains(st.Endpoint, ".ai")
	messages := []map[string]string{{"role": "user", "content": "hi"}}
	bodyMap := map[string]interface{}{
		"model":      model,
		"messages":   messages,
		"max_tokens": 1,
		"stream":     true,
	}
	endpoint := st.Endpoint
	requestHeaders := headers(st)
	if intl {
		// 国际版要求官方客户端身份头，聊天域名也与签到域名不同
		endpoint = "https://www.codebuddy.ai"
		requestHeaders = intlHeaders(st)
		messages = append([]map[string]string{{"role": "system", "content": "You are a helpful assistant."}}, messages...)
		bodyMap["messages"] = messages
		bodyMap["cache_retention"] = "long"
	}
	payload, err := json.Marshal(bodyMap)
	if err != nil {
		return "请求构造失败"
	}
	requestHeaders.Set("Accept", "text/event-stream")
	status, body, err := doChatRequest(endpoint+chatPath, payload, requestHeaders)
	if err != nil {
		return "网络错误：" + err.Error()
	}
	key := st.UID + "|" + model
	if status == http.StatusTooManyRequests || isRateLimited(body) {
		reset := parseResetTime(body)
		if reset.IsZero() {
			return "已限流（未返回重置时间）"
		}
		cache[key] = reset.Unix()
		return "已限流，重置 " + reset.Local().Format("01-02 15:04") + "（剩 " + durationLeft(reset) + "）"
	}
	if status == http.StatusOK {
		return "可用"
	}
	var failure struct {
		Msg string `json:"msg"`
	}
	_ = json.Unmarshal(body, &failure)
	if failure.Msg != "" {
		return fmt.Sprintf("跳过（HTTP %d: %s）", status, failure.Msg)
	}
	return fmt.Sprintf("HTTP %d", status)
}

var resetMessageRE = regexp.MustCompile(
	"(?:(?:will\\s+)?reset at|将在)\\s*(\\d{4}-\\d{2}-\\d{2}[ T]\\d{2}:\\d{2}:\\d{2})\\s*(?:UTC\\+8|\\+08:00)")

func isRateLimited(body []byte) bool {
	var obj map[string]interface{}
	if json.Unmarshal(body, &obj) != nil {
		return false
	}
	if code, ok := obj["code"].(float64); ok && (int(code) == 6004 || int(code) == 429) {
		return true
	}
	if data, ok := obj["data"].(map[string]interface{}); ok {
		if code, ok := data["code"].(float64); ok && (int(code) == 6004 || int(code) == 429) {
			return true
		}
	}
	message, _ := obj["msg"].(string)
	return strings.Contains(message, "usage exceeds frequency limit") ||
		strings.Contains(message, "超出频率限制")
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
	if match := resetMessageRE.FindStringSubmatch(text); len(match) == 2 {
		location := time.FixedZone("UTC+8", 8*60*60)
		if parsed, err := time.ParseInLocation("2006-01-02 15:04:05", match[1], location); err == nil {
			return parsed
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
