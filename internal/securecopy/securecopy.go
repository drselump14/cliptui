// Package securecopy copies without the copy entering cliptui's history:
// either the front app's selection (it pauses the daemon, sends ⌘C, and
// marks what was copied) or given text, in both cases marked as concealed
// (org.nspasteboard.ConcealedType), so cliptui and other clipboard
// managers that honor the convention skip it.
package securecopy

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ConcealedType is the nspasteboard.org marker for secret content.
const ConcealedType = "org.nspasteboard.ConcealedType"

// maxPause bounds how far ahead a pause file may reach: a stale or bogus
// file can never stop the daemon recording for long.
const maxPause = time.Minute

// PauseFile is where the pause deadline lives, next to the history db.
func PauseFile(dataDir string) string { return filepath.Join(dataDir, "pause-until") }

// Pause asks the daemon to skip clipboard changes until now+d.
func Pause(file string, d time.Duration) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, []byte(time.Now().Add(d).Format(time.RFC3339Nano)), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// Paused reports whether the daemon should skip a change seen at now.
func Paused(file string, now time.Time) bool {
	b, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	until, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(b)))
	if err != nil {
		return false
	}
	return now.Before(until) && until.Sub(now) <= maxPause
}

// Options tune Copy.
type Options struct {
	PauseFile string
	Wait      time.Duration // how long to wait for the app to copy
	Clear     time.Duration // empty the clipboard after this, if still ours (0: never)
}

// ErrNothingCopied means ⌘C didn't change the clipboard: nothing selected,
// or the front app has no Copy.
var ErrNothingCopied = errors.New("nothing was copied (nothing selected?)")

// Copy copies the front app's selection as a concealed clip. It returns
// the clipboard's change count after marking, for ClearIf.
func Copy(o Options) (int, error) {
	if !trusted() {
		return 0, errors.New("not allowed to send keystrokes: give the app that runs this " +
			"(Hammerspoon, skhd, your terminal) Accessibility access in System Settings > Privacy & Security")
	}
	// Long enough to cover ⌘C, the app's copy and the rewrite below.
	if err := Pause(o.PauseFile, o.Wait+2*time.Second); err != nil {
		return 0, fmt.Errorf("pause daemon: %w", err)
	}
	before := changeCount()
	if err := sendCopy(); err != nil {
		_ = Pause(o.PauseFile, 0)
		return 0, err
	}
	deadline := time.Now().Add(o.Wait)
	for changeCount() == before {
		if time.Now().After(deadline) {
			_ = Pause(o.PauseFile, 0)
			return 0, ErrNothingCopied
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Give the app a moment to finish writing every type it offers.
	time.Sleep(30 * time.Millisecond)
	n, err := conceal()
	if err != nil {
		// The unmarked copy is on the clipboard; keep the daemon off it a
		// while longer, but don't leave the secret there.
		clearPasteboard()
		_ = Pause(o.PauseFile, 2*time.Second)
		return 0, fmt.Errorf("mark as concealed: %w (clipboard cleared)", err)
	}
	// The marker now keeps it out; the pause only has to outlast a daemon
	// poll that may have read the unmarked copy a moment ago.
	if err := Pause(o.PauseFile, 1500*time.Millisecond); err != nil {
		return n, fmt.Errorf("pause daemon: %w", err)
	}
	return n, nil
}

// CopyText puts text on the clipboard marked as concealed, keeping the
// daemon off it meanwhile, and returns the change count for ClearIf.
func CopyText(pauseFile string, text []byte) (int, error) {
	if err := Pause(pauseFile, 2*time.Second); err != nil {
		return 0, fmt.Errorf("pause daemon: %w", err)
	}
	n, err := writeConcealed(text)
	if err != nil {
		_ = Pause(pauseFile, 0)
		return 0, err
	}
	// The write carries the marker, so a short pause is plenty.
	if err := Pause(pauseFile, time.Second); err != nil {
		return n, fmt.Errorf("pause daemon: %w", err)
	}
	return n, nil
}

// ClearIf empties the clipboard if nothing was copied since it held
// change count n.
func ClearIf(n int) bool {
	if changeCount() != n {
		return false
	}
	clearPasteboard()
	return true
}
