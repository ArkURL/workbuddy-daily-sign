package main

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"testing"
	"time"
)

func TestParseResetTime(t *testing.T) {
	cases := []struct {
		body     string
		wantUnix int64
	}{
		{`{"resetTime":1797564929}`, 1797564929},
		{`{"reset_time":1797564929000}`, 1797564929},
		{`{"data":{"resetTime":1797564929}}`, 1797564929},
		{`{"resetTime":"2026-12-18T12:00:00+08:00"}`, 1797566400},
	}
	for _, c := range cases {
		got := parseResetTime([]byte(c.body))
		if got.Unix() != c.wantUnix {
			t.Errorf("parseResetTime(%s) = %d, want %d", c.body, got.Unix(), c.wantUnix)
		}
	}
}

func TestApplyFilter(t *testing.T) {
	m := tuiModel{models: []modelOption{{ID: "alpha"}, {ID: "beta"}, {ID: "deepseek-v4.1-flash"}}}
	m.applyFilter()
	if len(m.filtered) != 3 {
		t.Fatalf("empty filter: got %d, want 3", len(m.filtered))
	}
	m.input.SetValue("deepseek")
	m.applyFilter()
	if len(m.filtered) != 1 || m.filtered[0].ID != "deepseek-v4.1-flash" {
		t.Fatalf("filtered: got %v", m.filtered)
	}
}
func TestParseResetTimeFromMessage(t *testing.T) {
	body := []byte(`{"code":6004,"msg":"usage exceeds frequency limit, but don't worry, your usage will reset at 2026-12-18 15:43:00 UTC+8"}`)
	want := time.Date(2026, 12, 18, 15, 43, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	got := parseResetTime(body)
	if !got.Equal(want) {
		t.Fatalf("parseResetTime(msg) = %v, want %v", got, want)
	}
}

func TestParseResetTimeChineseMessage(t *testing.T) {
	body := []byte(`{"code":6004,"msg":"使用量超出频率限制，将在 2026-12-18 15:43:00 UTC+8 重置"}`)
	want := time.Date(2026, 12, 18, 15, 43, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	if got := parseResetTime(body); !got.Equal(want) {
		t.Fatalf("parseResetTime(zh msg) = %v, want %v", got, want)
	}
}

func TestIsRateLimited(t *testing.T) {
	cases := []struct {
		body string
		want bool
	}{
		{`{"code":6004,"msg":"usage exceeds frequency limit"}`, true},
		{`{"code":0,"msg":"OK"}`, false},
		{`{"msg":"usage exceeds frequency limit, reset at 2026-12-18 15:43:00 UTC+8"}`, true},
		{`{"msg":"超出频率限制"}`, true},
		{`not json`, false},
	}
	for _, c := range cases {
		if got := isRateLimited([]byte(c.body)); got != c.want {
			t.Errorf("isRateLimited(%s) = %v, want %v", c.body, got, c.want)
		}
	}
}

func TestContainsFold(t *testing.T) {
	if !containsFold("DeepSeek-V4.1-Flash", "deepseek") {
		t.Error("case-insensitive match failed")
	}
	if containsFold("glm-5.4", "deepseek") {
		t.Error("unexpected match")
	}
}

func TestCountTargets(t *testing.T) {
	m := tuiModel{accounts: []account{{Name: "a"}, {Name: "b"}, {Name: "c"}}}
	if got := m.countTargets(); got != 3 {
		t.Fatalf("countTargets() = %d, want 3", got)
	}
	m.filterName = "b"
	if got := m.countTargets(); got != 1 {
		t.Fatalf("countTargets(filtered) = %d, want 1", got)
	}
}

func TestDurationLeft(t *testing.T) {
	if got := durationLeft(time.Now().Add(-time.Hour)); got != "已过期" {
		t.Fatalf("past = %s", got)
	}
	if got := durationLeft(time.Now().Add(30 * time.Minute)); !strings.Contains(got, "分钟") {
		t.Fatalf("minutes = %s", got)
	}
	if got := durationLeft(time.Now().Add(3 * time.Hour)); !strings.Contains(got, "小时") {
		t.Fatalf("hours = %s", got)
	}
}
func TestResultEnterReturnsToSelect(t *testing.T) {
	m := tuiModel{stage: "result", models: []modelOption{{ID: "a"}}, filtered: []modelOption{{ID: "a"}},
		results: []queryResult{{Name: "a", Info: "可用"}}, progress: 1, total: 1}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	got, ok := next.(tuiModel)
	if !ok || got.stage != "select" {
		t.Fatalf("stage after Enter = %v", got)
	}
	if len(got.results) != 0 || got.progress != 0 || got.total != 0 {
		t.Fatalf("result state not reset: %+v", got)
	}
}

func TestResultQQuits(t *testing.T) {
	m := tuiModel{stage: "result"}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd == nil {
		t.Fatal("q should return a quit command")
	}
}
func TestIsRateLimitedNested(t *testing.T) {
	body := []byte(`{"data":{"code":6004,"msg":"usage exceeds frequency limit"}}`)
	if !isRateLimited(body) {
		t.Fatal("nested code 6004 should be rate limited")
	}
}

func TestParseResetTimeOffset(t *testing.T) {
	body := []byte(`{"code":6004,"msg":"usage exceeds frequency limit, reset at 2026-12-18 15:43:00 +08:00"}`)
	want := time.Date(2026, 12, 18, 15, 43, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	if got := parseResetTime(body); !got.Equal(want) {
		t.Fatalf("parseResetTime(+08:00) = %v, want %v", got, want)
	}
}
func TestToggleForceInSelect(t *testing.T) {
	m := tuiModel{stage: "select", filtered: []modelOption{{ID: "a"}}}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	got, ok := next.(tuiModel)
	if !ok || !got.force {
		t.Fatal("f should enable force mode")
	}
	next, _ = got.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	got = next.(tuiModel)
	if got.force {
		t.Fatal("second f should disable force mode")
	}
}
func TestLimitModelOptions(t *testing.T) {
	models := []modelOption{{ID: "cn-a"}, {ID: "cn-b"}, {ID: "deepseek-v4.1-flash-sg"}}
	if got := limitModelOptions(models, 0); len(got) != 3 || got[2].ID != "deepseek-v4.1-flash-sg" {
		t.Fatalf("limit 0 should keep all: %v", got)
	}
	if got := limitModelOptions(models, 2); len(got) != 2 {
		t.Fatalf("limit 2 should truncate: %v", got)
	}
}

func TestFormatCredits(t *testing.T) {
	cases := map[string]string{
		"x0.29 credits": "x0.29",
		"x0.00":         "x0.00",
		"":              "-",
	}
	for raw, want := range cases {
		if got := formatCredits(raw); got != want {
			t.Errorf("formatCredits(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestSortModelOptions(t *testing.T) {
	options := []modelOption{{ID: "glm-5.4"}, {ID: "deepseek-v4.1-flash"}, {ID: "DeepSeek-V4.1-Flash-SG"}}
	sortModelOptions(options)
	if options[0].ID != "deepseek-v4.1-flash" || options[1].ID != "DeepSeek-V4.1-Flash-SG" || options[2].ID != "glm-5.4" {
		t.Fatalf("unexpected order: %+v", options)
	}
}

func TestTUIViewGroupsByRealmWithCredits(t *testing.T) {
	m := tuiModel{stage: "select", width: 100, height: 30,
		models: []modelOption{
			{ID: "glm-5.4", Credits: "x0.30", Realm: "cn"},
			{ID: "deepseek-v4.1-flash", Credits: "x0.29", Realm: "cn"},
			{ID: "deepseek-v4.1-flash-sg", Credits: "x0.11", Realm: "intl"},
		}}
	m.applyFilter()
	view := m.View()
	cn := strings.Index(view, "国内版")
	intl := strings.Index(view, "国际版")
	if cn < 0 || intl < 0 || cn > intl {
		t.Fatalf("expected cn before intl: cn=%d intl=%d", cn, intl)
	}
	if !strings.Contains(view, "模型 ID") || !strings.Contains(view, "积分倍率") {
		t.Fatalf("table header missing: %s", view)
	}
	if !strings.Contains(view, "deepseek-v4.1-flash-sg") || !strings.Contains(view, "x0.11") {
		t.Fatalf("credits missing in view: %s", view)
	}
}
func TestRealmOf(t *testing.T) {
	if got := realmOf(&state{Domain: "www.codebuddy.cn"}); got != "cn" {
		t.Fatalf("cn realm = %s", got)
	}
	if got := realmOf(&state{Domain: "www.codebuddy.ai"}); got != "intl" {
		t.Fatalf("intl realm = %s", got)
	}
}

func TestAccountSelectedByRealm(t *testing.T) {
	m := tuiModel{accounts: []account{
		{Name: "cn-1", State: state{Domain: "www.codebuddy.cn", Endpoint: "https://copilot.tencent.com"}},
		{Name: "intl-1", State: state{Domain: "www.codebuddy.ai", Endpoint: "https://www.workbuddy.ai"}},
	}}
	if got := m.countTargets(); got != 2 {
		t.Fatalf("all accounts = %d, want 2", got)
	}
	m.selectedRealm = "cn"
	if got := m.countTargets(); got != 1 {
		t.Fatalf("cn only = %d, want 1", got)
	}
	m.selectedRealm = "intl"
	if got := m.countTargets(); got != 1 {
		t.Fatalf("intl only = %d, want 1", got)
	}
	m.realmFilter = "cn"
	if got := m.countTargets(); got != 0 {
		t.Fatalf("realm filter should intersect selection: %d", got)
	}
}
func TestTabCyclesRealm(t *testing.T) {
	m := tuiModel{stage: "select", models: []modelOption{
		{ID: "cn-model", Realm: "cn"},
		{ID: "intl-model", Realm: "intl"},
	}}
	m.applyFilter()
	if len(m.filtered) != 2 {
		t.Fatalf("all = %d, want 2", len(m.filtered))
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	got := next.(tuiModel)
	if got.realmTab != "cn" || len(got.filtered) != 1 || got.filtered[0].ID != "cn-model" {
		t.Fatalf("tab cn: realm=%q filtered=%v", got.realmTab, got.filtered)
	}
	next, _ = got.Update(tea.KeyMsg{Type: tea.KeyTab})
	got = next.(tuiModel)
	if got.realmTab != "intl" || len(got.filtered) != 1 || got.filtered[0].ID != "intl-model" {
		t.Fatalf("tab intl: realm=%q filtered=%v", got.realmTab, got.filtered)
	}
	next, _ = got.Update(tea.KeyMsg{Type: tea.KeyTab})
	got = next.(tuiModel)
	if got.realmTab != "" || len(got.filtered) != 2 {
		t.Fatalf("tab all: realm=%q filtered=%v", got.realmTab, got.filtered)
	}
}
func TestPinModelMovesToTopAndPersists(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := tuiModel{stage: "select", models: []modelOption{
		{ID: "a", Realm: "cn", Credits: "x0.1"},
		{ID: "b", Realm: "cn", Credits: "x0.2"},
		{ID: "c", Realm: "intl", Credits: "x0.3"},
	}, pinned: map[string]bool{}}
	m.applyFilter()
	m.cursor = 1
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	got := next.(tuiModel)
	if len(got.filtered) != 3 || got.filtered[0].ID != "b" {
		t.Fatalf("pinned model should be first: %v", got.filtered)
	}
	if !got.pinned["cn|b"] {
		t.Fatal("pinned set missing key")
	}
	loaded := loadPinnedModels()
	if len(loaded) != 1 || loaded[0] != "cn|b" {
		t.Fatalf("persisted pins = %v", loaded)
	}
	next, _ = got.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	got = next.(tuiModel)
	if got.pinned["cn|b"] || len(got.pinnedOrder) != 0 {
		t.Fatalf("unpin failed: %+v", got.pinnedOrder)
	}
}
