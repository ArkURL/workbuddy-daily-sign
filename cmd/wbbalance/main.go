// Command wbbalance prints the available credit balance for every account in accounts.json.
//
// It is intentionally standalone: no third-party packages, one binary, no Python needed at query time.
// Credentials are read from the same local store that tools/extract_local.py writes (gitignored, mode 0600).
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
	defaultEndpoint      = "https://copilot.tencent.com"
	balancePath          = "/billing/meter/get-user-resource-summary" // no /v2, on purpose
	refreshPath          = "/v2/plugin/auth/token/refresh"
	refreshMarginSeconds = int64(120)
	requestTimeout       = 20 * time.Second
	userAgent            = "WorkBuddy"
)

var errUnauthorized = errors.New("unauthorized")

type state struct {
	UID              string `json:"uid"`
	AccessToken      string `json:"accessToken"`
	RefreshToken     string `json:"refreshToken"`
	AccessExpiresAt  int64  `json:"accessExpiresAt,omitempty"`
	RefreshExpiresAt int64  `json:"refreshExpiresAt,omitempty"`
	Domain           string `json:"domain,omitempty"`
	EnterpriseID     string `json:"enterpriseId,omitempty"`
	Endpoint         string `json:"endpoint,omitempty"`
}

type account struct {
	Name  string `json:"name"`
	Home  string `json:"home,omitempty"`
	State state  `json:"state"`
}

type creditPackage struct {
	Code   string `json:"PackageCode"`
	Total  string `json:"CycleTotalCapacity"`
	Remain string `json:"CycleRemainCapacity"`
	Used   string `json:"CycleUsedCapacity"`
	Unit   string `json:"CapacityUnit"`
}

type summary struct {
	TotalCredits json.Number     `json:"TotalCredits"`
	Packages     []creditPackage `json:"Packages"`
	IsPaidUser   bool            `json:"IsPaidUser"`
}

type apiResponse struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type result struct {
	Name       string  `json:"name"`
	UID        string  `json:"uid"`
	Balance    float64 `json:"balance"`
	Total      float64 `json:"total"`
	Packages   int     `json:"packages"`
	ModelReset string  `json:"model_reset,omitempty"`
	Error      string  `json:"error,omitempty"`
}

type detail struct {
	Name string
	Rows [][]string
}

type refreshData struct {
	AccessToken      string `json:"accessToken"`
	RefreshToken     string `json:"refreshToken"`
	ExpiresIn        int64  `json:"expiresIn"`
	RefreshExpiresIn int64  `json:"refreshExpiresIn"`
	Domain           string `json:"domain"`
}

func main() {
	store := flag.String("store", "", "accounts.json 路径（默认 ./accounts.json，或环境变量 WORKBUDDY_ACCOUNTS_FILE）")
	filter := flag.String("name", "", "只查询指定账号（name 字段）")
	asJSON := flag.Bool("json", false, "输出 JSON 而不是表格")
	verbose := flag.Bool("verbose", false, "显示每个积分包的明细")
	model := flag.String("model", "deepseek-v4.1-flash", "检查该模型的 429 重置时间（发 1 token 的极小请求）；传空字符串可关闭")
	flag.Parse()

	if err := run(*store, *filter, *asJSON, *verbose, *model); err != nil {
		fmt.Fprintln(os.Stderr, "wbbalance:", err)
		os.Exit(1)
	}
}

func run(storeFlag, filter string, asJSON, verbose bool, model string) error {
	path, fromEnv, err := resolveStore(storeFlag)
	if err != nil {
		return err
	}
	accounts, fromEnv, err := loadAccounts(path)
	if err != nil {
		return err
	}
	if len(accounts) == 0 {
		return errors.New("账本里没有账号，先跑 tools/extract_local.py 导出")
	}

	changed := false
	results := make([]result, 0, len(accounts))
	details := make([]detail, 0, len(accounts))
	resets := make([][]string, 0, len(accounts))
	resetCache := map[string]int64{}
	if model != "" {
		resetCache = loadResetCache()
	}
	for i := range accounts {
		acc := &accounts[i]
		if filter != "" && acc.Name != filter {
			continue
		}
		st := &acc.State
		if st.Endpoint == "" {
			st.Endpoint = defaultEndpoint
		}
		if st.AccessToken == "" {
			results = append(results, result{Name: acc.Name, UID: shortUID(st.UID), Error: "缺少 accessToken"})
			continue
		}

		if needsRefresh(st) {
			if err := refresh(st); err != nil {
				results = append(results, result{Name: acc.Name, UID: shortUID(st.UID), Error: "续期失败：" + err.Error()})
				continue
			}
			changed = true
		}

		sum, err := queryBalance(st)
		if errors.Is(err, errUnauthorized) && st.RefreshToken != "" {
			if refreshErr := refresh(st); refreshErr == nil {
				changed = true
				sum, err = queryBalance(st)
			}
		}
		if err != nil {
			results = append(results, result{Name: acc.Name, UID: shortUID(st.UID), Error: err.Error()})
			continue
		}

		entry := result{
			Name:     acc.Name,
			UID:      shortUID(st.UID),
			Balance:  toFloat(sum.TotalCredits),
			Total:    sumTotal(sum.Packages),
			Packages: len(sum.Packages),
		}
		if model != "" {
			entry.ModelReset = checkModelReset(st, model, resetCache)
			resets = append(resets, []string{acc.Name, entry.ModelReset})
		}
		results = append(results, entry)
		if verbose {
			rows := make([][]string, 0, len(sum.Packages))
			for _, p := range sum.Packages {
				rows = append(rows, []string{p.Code, amount(p.Remain), amount(p.Used), amount(p.Total)})
			}
			details = append(details, detail{Name: acc.Name, Rows: rows})
		}
	}

	if changed && !fromEnv && path != "" {
		if err := saveAccounts(path, accounts); err != nil {
			fmt.Fprintln(os.Stderr, "wbbalance: 轮换后的凭据写回失败：", err)
		}
	}

	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(results)
	}

	rows := make([][]string, 0, len(results))
	failed := false
	for _, r := range results {
		if r.Error != "" {
			failed = true
			rows = append(rows, []string{r.Name, r.UID, "ERROR", "-", r.Error})
			continue
		}
		rows = append(rows, []string{r.Name, r.UID, fmt.Sprintf("%.2f", r.Balance),
			fmt.Sprintf("%.2f", r.Total), strconv.Itoa(r.Packages)})
	}
	fmt.Printf("查询时间：%s\n\n", time.Now().Format("2006-01-02 15:04:05 MST"))
	printTable([]string{"账号", "uid", "可用积分", "总额度", "积分包数"}, rows,
		[]bool{false, false, true, true, false})
	for _, d := range details {
		fmt.Printf("\n[%s]\n", d.Name)
		printTable([]string{"积分包", "剩余", "已用", "额度"}, d.Rows, []bool{false, true, true, true})
	}
	if model != "" {
		fmt.Printf("\n模型重置（%s）\n", model)
		printTable([]string{"账号", "状态"}, resets, []bool{false, false})
		saveResetCache(resetCache)
	}
	if failed {
		os.Exit(1)
	}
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
		// 新位置还没有、老仓库里的账本还在时继续用老位置，避免升级后突然查不到
		if _, statErr := os.Stat("accounts.json"); statErr != nil {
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

func loadAccounts(path string) ([]account, bool, error) {
	raw, err := os.ReadFile(path)
	fromEnv := false
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, false, err
		}
		if envJSON := os.Getenv("WORKBUDDY_ACCOUNTS"); envJSON != "" {
			raw = []byte(envJSON)
			fromEnv = true
		} else {
			return nil, false, fmt.Errorf("找不到账本 %s（可用 --store 或 WORKBUDDY_ACCOUNTS_FILE 指定；也可用 WORKBUDDY_ACCOUNTS）", path)
		}
	}
	var accounts []account
	if err := json.Unmarshal(raw, &accounts); err != nil {
		return nil, fromEnv, fmt.Errorf("账本不是合法的 JSON 数组：%w", err)
	}
	return accounts, fromEnv, nil
}

func saveAccounts(path string, accounts []account) error {
	tmp := path + ".tmp"
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(file)
	encoder.SetEscapeHTML(false)
	err = encoder.Encode(accounts)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Chmod(tmp, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func needsRefresh(st *state) bool {
	if st.AccessExpiresAt <= 0 {
		return false
	}
	return time.Now().Unix() >= st.AccessExpiresAt-refreshMarginSeconds
}

func headers(st *state, extra map[string]string) http.Header {
	h := http.Header{}
	h.Set("Accept", "application/json")
	h.Set("Content-Type", "application/json")
	h.Set("User-Agent", userAgent)
	if st.AccessToken != "" {
		h.Set("Authorization", "Bearer "+st.AccessToken)
	}
	if st.Domain != "" {
		h.Set("X-Domain", st.Domain)
	}
	if st.EnterpriseID != "" {
		h.Set("X-Enterprise-Id", st.EnterpriseID)
		h.Set("X-Tenant-Id", st.EnterpriseID)
	}
	for key, value := range extra {
		h.Set(key, value)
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
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body, err
}

func refresh(st *state) error {
	if st.RefreshToken == "" {
		return errors.New("没有 refreshToken，无法续期")
	}
	if st.RefreshExpiresAt > 0 && time.Now().Unix() >= st.RefreshExpiresAt {
		return errors.New("refreshToken 已过期，请重新导出")
	}
	extra := map[string]string{
		"X-Refresh-Token":       st.RefreshToken,
		"X-Auth-Refresh-Source": "plugin",
	}
	refreshHeaders := headers(st, extra)
	refreshHeaders.Del("Authorization") // 续期只认 X-Refresh-Token
	code, body, err := post(st.Endpoint+refreshPath, refreshHeaders, []byte("{}"))
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("续期返回 HTTP %d", code)
	}
	var raw apiResponse
	if err := json.Unmarshal(body, &raw); err != nil {
		return err
	}
	var data refreshData
	if err := json.Unmarshal(raw.Data, &data); err != nil {
		return err
	}
	if data.AccessToken == "" {
		return errors.New("续期响应里没有 accessToken")
	}
	now := time.Now().Unix()
	st.AccessToken = data.AccessToken
	if data.RefreshToken != "" {
		st.RefreshToken = data.RefreshToken
	}
	if data.ExpiresIn > 0 {
		st.AccessExpiresAt = now + data.ExpiresIn
	}
	if data.RefreshExpiresIn > 0 {
		st.RefreshExpiresAt = now + data.RefreshExpiresIn
	}
	if data.Domain != "" {
		st.Domain = data.Domain
	}
	return nil
}

func queryBalance(st *state) (*summary, error) {
	code, body, err := post(st.Endpoint+balancePath, headers(st, nil), []byte("{}"))
	if err != nil {
		return nil, err
	}
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		return nil, errUnauthorized
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("余额接口返回 HTTP %d", code)
	}
	var raw apiResponse
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	if raw.Code != 0 {
		return nil, fmt.Errorf("余额接口返回 code=%d: %s", raw.Code, raw.Msg)
	}
	var sum summary
	if err := json.Unmarshal(raw.Data, &sum); err != nil {
		return nil, err
	}
	if string(sum.TotalCredits) == "" {
		return nil, errors.New("余额响应里没有 TotalCredits")
	}
	return &sum, nil
}

func toFloat(number json.Number) float64 {
	value, err := strconv.ParseFloat(string(number), 64)
	if err != nil {
		return 0
	}
	return value
}

func sumTotal(packages []creditPackage) float64 {
	var total float64
	for _, p := range packages {
		value, err := strconv.ParseFloat(p.Total, 64)
		if err == nil {
			total += value
		}
	}
	return total
}

func shortUID(uid string) string {
	if len(uid) > 8 {
		return uid[:8]
	}
	return uid
}

// 表头是中文，tabwriter 按字节/符文算宽度会把中文算窄，这里按显示宽度手工对齐。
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
	if err != nil {
		return result
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return map[string]int64{}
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
	if err := os.WriteFile(tmp, raw, 0600); err != nil {
		return
	}
	os.Rename(tmp, path)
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
			end := strings.IndexAny(fragment, ",}<")
			if end > 0 {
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
	headers := headers(st, nil)
	headers.Set("Accept", "text/event-stream")
	req, err := http.NewRequest(http.MethodPost, st.Endpoint+"/v2/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return "请求构造失败"
	}
	req.Header = headers
	client := &http.Client{Timeout: 20 * time.Second}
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
				line.WriteString("  ") // 列间固定留两格，避免数字列和后面的列粘在一起
			}
		}
		fmt.Println(strings.TrimRight(line.String(), " "))
	}
	writeRow(headers)
	for _, row := range rows {
		writeRow(row)
	}
}

func amount(value string) string {
	number, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return value
	}
	return fmt.Sprintf("%.2f", number)
}
