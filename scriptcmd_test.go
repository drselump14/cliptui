package main

import (
	"slices"
	"testing"
)

func TestScriptEnvFillsOnlyUnset(t *testing.T) {
	environ := []string{"HOME=/h", "CLIPTUI_S3_BUCKET=from-shell"}
	got := scriptEnv(environ, map[string]string{
		"CLIPTUI_S3_BUCKET":   "from-config",
		"CLIPTUI_S3_ENDPOINT": "https://e",
	})
	want := []string{"HOME=/h", "CLIPTUI_S3_BUCKET=from-shell", "CLIPTUI_S3_ENDPOINT=https://e"}
	if !slices.Equal(got, want) {
		t.Errorf("scriptEnv = %v, want %v", got, want)
	}
	if len(environ) != 2 {
		t.Errorf("scriptEnv changed its input: %v", environ)
	}
}
