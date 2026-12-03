package clipops

import (
	"os/exec"
	"testing"
	"time"

	"cliptui/internal/config"
	"cliptui/internal/store"
)

// Clip text must reach the command as one literal argument, never as
// shell syntax.
func TestExpandActionQuoting(t *testing.T) {
	texts := []string{
		"plain",
		"it's quoted",
		"$(echo injected) `echo injected` ; echo injected",
		"'; echo injected; '",
		"multi\nline\ttext",
		"",
	}
	for _, text := range texts {
		cmd := ExpandAction("printf %s {{text}}", store.Clip{Text: text})
		out, err := exec.Command("sh", "-c", cmd).Output()
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if string(out) != text {
			t.Errorf("text %q came out as %q (cmd %s)", text, out, cmd)
		}
	}
}

func TestExpandActionFile(t *testing.T) {
	c := store.Clip{Kind: store.KindImage, ImagePath: "/tmp/a b/it's.png"}
	out, err := exec.Command("sh", "-c", ExpandAction("printf %s {{file}}", c)).Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != c.ImagePath {
		t.Errorf("got %q", out)
	}
}

// The clip reaches an action on stdin and as CLIPTUI_* variables too.
func TestActionCmdStdinAndEnv(t *testing.T) {
	c := store.Clip{ID: "abc123", Kind: store.KindText, Text: "s3cret 'x'\nline2"}
	cmd, err := ActionCmd(config.Action{Cmd: `cat; printf '|%s|%s' "$CLIPTUI_ID" "$CLIPTUI_KIND"`}, c, "")
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if want := c.Text + "|abc123|text"; string(out) != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

func TestClearCutoff(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	for span, want := range map[string]time.Time{
		"5m":  now.Add(-5 * time.Minute),
		"10M": now.Add(-10 * time.Minute),
		"1h":  now.Add(-time.Hour),
		"2d":  now.Add(-48 * time.Hour),
		"all": {},
	} {
		got, err := ClearCutoff(span, now)
		if err != nil || !got.Equal(want) {
			t.Errorf("ClearCutoff(%q) = %v, %v; want %v", span, got, err, want)
		}
	}
	for _, bad := range []string{"", "5", "-5m", "0m", "xd", "soon"} {
		if _, err := ClearCutoff(bad, now); err == nil {
			t.Errorf("ClearCutoff(%q) accepted", bad)
		}
	}
}
