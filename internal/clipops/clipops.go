// Package clipops holds the clip operations shared by every front end
// (the Bubble Tea TUI and the native macOS panel, which drives them
// through cliptui's subcommands): pin, delete, and running user actions.
// Keeping them here means the iCloud mirror and image blobs stay in step
// no matter which UI made the change.
package clipops

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"cliptui/internal/config"
	"cliptui/internal/mirror"
	"cliptui/internal/store"
)

// TogglePin flips a clip's pinned flag and mirrors the change.
func TogglePin(st *store.Store, id string) (store.Clip, error) {
	if err := st.TogglePin(id); err != nil {
		return store.Clip{}, err
	}
	c, err := st.Get(id)
	if err != nil {
		return c, err
	}
	if mirror.Available() {
		_ = mirror.Write(c)
	}
	return c, nil
}

// Delete removes a clip, its mirror files, and its image blob. Blobs are
// keyed by content hash and the store's hash column is unique, so the
// clip was the blob's only owner.
func Delete(st *store.Store, c store.Clip) error {
	if err := st.Delete(c.ID); err != nil {
		return err
	}
	mirror.Remove(c.ID)
	if c.Kind == store.KindImage && c.ImagePath != "" {
		_ = os.Remove(c.ImagePath)
	}
	return nil
}

// ClearSince removes unpinned clips copied at or after since (all of
// them for a zero since), with their mirror files and image blobs, and
// returns how many went.
func ClearSince(st *store.Store, since time.Time) (int, error) {
	gone, err := st.ClearSince(since)
	for _, c := range gone {
		mirror.Remove(c.ID)
		if c.Kind == store.KindImage && c.ImagePath != "" {
			_ = os.Remove(c.ImagePath)
		}
	}
	return len(gone), err
}

// ClearSpans are the spans offered for clearing, in the TUI and panel.
// "all" is left out on purpose: wiping history is CLI-only (cliptui clear all).
var ClearSpans = []string{"5m", "15m"}

// ClearCutoff turns a span ("5m", "1h30m", "2d", or "all") into the time
// ClearSince clears from: now minus the span, or zero for "all".
func ClearCutoff(span string, now time.Time) (time.Time, error) {
	span = strings.TrimSpace(strings.ToLower(span))
	if span == "all" {
		return time.Time{}, nil
	}
	var d time.Duration
	var err error
	if days, ok := strings.CutSuffix(span, "d"); ok {
		var n int
		n, err = strconv.Atoi(days)
		d = time.Duration(n) * 24 * time.Hour
	} else {
		d, err = time.ParseDuration(span)
	}
	if err != nil || d <= 0 {
		return time.Time{}, fmt.Errorf("bad span %q: want e.g. 5m, 10m, 1h, 2d or all", span)
	}
	return now.Add(-d), nil
}

// FindAction returns the action bound to key.
func FindAction(actions []config.Action, key string) (config.Action, bool) {
	for _, a := range actions {
		if a.Key == key {
			return a, true
		}
	}
	return config.Action{}, false
}

// Applies reports why a can't run on c (rule is the name of the rule
// that matched c, "" if none), or "" if it can.
func Applies(a config.Action, c store.Clip, rule string) string {
	if a.When != "" && a.When != string(c.Kind) {
		return fmt.Sprintf("%s: only for %s clips", ActionName(a), a.When)
	}
	if a.Rule != "" && a.Rule != rule {
		return fmt.Sprintf("%s: only for %s clips", ActionName(a), a.Rule)
	}
	return ""
}

// ActionCmd builds the shell command for running a on c, or an error if
// a doesn't apply to c (see Applies).
func ActionCmd(a config.Action, c store.Clip, rule string) (*exec.Cmd, error) {
	if why := Applies(a, c, rule); why != "" {
		return nil, errors.New(why)
	}
	return ClipCmd(a.Cmd, c), nil
}

// ClipCmd is a user command run on c, through sh -c with {{text}} and
// {{file}} expanded. The clip also arrives on stdin and in the
// environment: unlike the expanded {{text}}, neither shows up in ps, and
// stdin has no size limit. Secrets belong there.
func ClipCmd(line string, c store.Clip) *exec.Cmd {
	cmd := exec.Command("sh", "-c", ExpandAction(line, c))
	cmd.Stdin = strings.NewReader(c.Text)
	cmd.Env = append(os.Environ(),
		"CLIPTUI_ID="+c.ID,
		"CLIPTUI_KIND="+string(c.Kind),
		"CLIPTUI_FILE="+c.ImagePath,
	)
	return cmd
}

func ActionName(a config.Action) string {
	if a.Name != "" {
		return a.Name
	}
	return a.Key
}

// ExpandAction substitutes {{text}} and {{file}} as single-quoted shell
// words, so clip content (which we don't control) can never inject shell
// syntax. Placeholders must therefore be used bare, not inside quotes.
func ExpandAction(cmd string, c store.Clip) string {
	cmd = strings.ReplaceAll(cmd, "{{text}}", ShellQuote(c.Text))
	cmd = strings.ReplaceAll(cmd, "{{file}}", ShellQuote(c.ImagePath))
	return cmd
}

// ShellQuote is the standard POSIX-safe quoting: wrap in single quotes and
// replace each embedded single quote with the four characters ' \ ' '
// run together (close the string, an escaped quote, reopen it).
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
