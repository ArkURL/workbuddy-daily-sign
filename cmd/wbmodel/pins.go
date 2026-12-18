package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func pinsPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "pinned-models.json"
	}
	return filepath.Join(home, ".config", "workbuddy-daily-sign", "pinned-models.json")
}

func loadPinnedModels() []string {
	raw, err := os.ReadFile(pinsPath())
	if err != nil {
		return nil
	}
	var order []string
	if err := json.Unmarshal(raw, &order); err != nil {
		return nil
	}
	return order
}

func savePinnedModels(order []string) {
	raw, err := json.MarshalIndent(order, "", "  ")
	if err != nil {
		return
	}
	path := pinsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err == nil {
		_ = os.Rename(tmp, path)
	}
}

func modelKey(option modelOption) string {
	return option.Realm + "|" + option.ID
}
