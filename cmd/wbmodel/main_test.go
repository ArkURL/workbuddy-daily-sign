package main

import "testing"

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
