package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestToFloat(t *testing.T) {
	if got := toFloat(json.Number("725.81")); got != 725.81 {
		t.Fatalf("toFloat = %v", got)
	}
}

func TestSumTotal(t *testing.T) {
	packages := []creditPackage{
		{Total: "100.50"},
		{Total: "20"},
	}
	if got := sumTotal(packages); got != 120.5 {
		t.Fatalf("sumTotal = %v", got)
	}
}

func TestShortUID(t *testing.T) {
	if got := shortUID("12345678-1111-2222-3333-444444444444"); got != "12345678" {
		t.Fatalf("shortUID = %s", got)
	}
}

func TestNeedsRefresh(t *testing.T) {
	now := time.Now().Unix()
	state := state{AccessExpiresAt: now + 3600}
	if needsRefresh(&state) {
		t.Fatal("fresh token should not refresh")
	}
	state.AccessExpiresAt = now + 30
	if !needsRefresh(&state) {
		t.Fatal("near-expiry token should refresh")
	}
}
