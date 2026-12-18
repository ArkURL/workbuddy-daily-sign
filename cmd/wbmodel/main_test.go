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
	m := tuiModel{models: []string{"alpha", "beta", "deepseek-v4.1-flash"}}
	m.applyFilter()
	if len(m.filtered) != 3 {
		t.Fatalf("empty filter: got %d, want 3", len(m.filtered))
	}
	m.input.SetValue("deepseek")
	m.applyFilter()
	if len(m.filtered) != 1 || m.filtered[0] != "deepseek-v4.1-flash" {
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
	m := tuiModel{stage: "result", models: []string{"a"}, filtered: []string{"a"},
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
	m := tuiModel{stage: "select", filtered: []string{"a"}}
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
