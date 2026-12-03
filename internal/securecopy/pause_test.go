package securecopy

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPause(t *testing.T) {
	f := PauseFile(t.TempDir())
	now := time.Now()
	if Paused(f, now) {
		t.Fatal("paused without a file")
	}
	if err := Pause(f, time.Second); err != nil {
		t.Fatal(err)
	}
	if !Paused(f, time.Now()) {
		t.Error("not paused right after Pause")
	}
	if Paused(f, time.Now().Add(2*time.Second)) {
		t.Error("still paused after the deadline")
	}
	if err := Pause(f, 0); err != nil {
		t.Fatal(err)
	}
	if Paused(f, time.Now()) {
		t.Error("Pause(0) didn't end the pause")
	}
}

func TestPausedIgnoresBadFiles(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "pause-until")
	for _, body := range []string{"garbage", time.Now().Add(time.Hour).Format(time.RFC3339Nano)} {
		if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if Paused(f, time.Now()) {
			t.Errorf("paused by %q", body)
		}
	}
}
