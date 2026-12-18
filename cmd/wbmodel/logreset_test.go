package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFakeLog(t *testing.T, reset time.Time, model string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, time.Now().Format("2006-01-02"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	uid := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	session := "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	now := time.Now().In(time.FixedZone("UTC+8", 8*60*60))
	stamp := now.Format("01/02/2006, 3:04:05 PM")
	lines := []string{
		"[" + stamp + ".000] [Info] [AuthDoInitProbe] uid=" + uid + " hasAccessToken=true",
		"[" + stamp + ".000] [Info] [ModelConfig] sessionId=" + session + ", resolved model=" + model + " for agent=cli",
		"[" + stamp + ".000] [Error] 429 usage exceeds frequency limit, your usage will reset at " +
			reset.In(time.FixedZone("UTC+8", 8*60*60)).Format("2006-01-02 15:04:05") +
			" UTC+8. (0123456789abcdef/" + session + ")",
	}
	path := filepath.Join(dir, "test.log")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestFindLogResetFromLog(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*60*60)
	want := time.Now().Add(2 * time.Hour).In(zone).Truncate(time.Second)
	root := writeFakeLog(t, want, "deepseek-v4.1-flash")
	t.Setenv("WORKBUDDY_LOG_DIRS", root)

	got, ok := findLogReset("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "deepseek-v4.1-flash")
	if !ok {
		t.Fatal("expected reset from log")
	}
	if got.Unix() != want.Unix() {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFindLogResetIgnoresStaleAndWrongModel(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*60*60)
	root := writeFakeLog(t, time.Now().Add(-time.Hour).In(zone), "deepseek-v4.1-flash")
	t.Setenv("WORKBUDDY_LOG_DIRS", root)
	if _, ok := findLogReset("", "deepseek-v4.1-flash"); ok {
		t.Fatal("stale reset should be ignored")
	}

	root = writeFakeLog(t, time.Now().Add(2*time.Hour).In(zone), "glm-5.4")
	t.Setenv("WORKBUDDY_LOG_DIRS", root)
	if _, ok := findLogReset("", "deepseek-v4.1-flash"); ok {
		t.Fatal("wrong model should be ignored")
	}
}
func TestLogRootsGeneric(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("WORKBUDDY_LOG_DIRS", "")
	for _, dir := range []string{
		filepath.Join(home, "any-home", ".codebuddy", "logs"),
		filepath.Join(home, ".codebuddy-ci", "second", ".codebuddy", "logs"),
	} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	joined := strings.Join(logRoots(), "|")
	if !strings.Contains(joined, filepath.Join("any-home", ".codebuddy", "logs")) {
		t.Fatalf("generic HOME log root missing: %s", joined)
	}
	if !strings.Contains(joined, filepath.Join(".codebuddy-ci", "second", ".codebuddy", "logs")) {
		t.Fatalf("CI log root missing: %s", joined)
	}
}
func TestLogResetInfoForce(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*60*60)
	root := writeFakeLog(t, time.Now().Add(2*time.Hour).In(zone), "deepseek-v4.1-flash")
	t.Setenv("WORKBUDDY_LOG_DIRS", root)
	if _, ok := logResetInfo("", "deepseek-v4.1-flash", false); !ok {
		t.Fatal("expected log info without force")
	}
	if info, ok := logResetInfo("", "deepseek-v4.1-flash", true); ok {
		t.Fatalf("force should skip log, got %s", info)
	}
}
