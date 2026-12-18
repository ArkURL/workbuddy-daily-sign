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
