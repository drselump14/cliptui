package clipops

import (
	"os/exec"
	"testing"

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
