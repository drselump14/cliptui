package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestNormalizeKey(t *testing.T) {
	ok := map[string]string{
		"j": "j", "G": "G", "shift+g": "G", "Ctrl+]": "ctrl+]", "control+V": "ctrl+v",
		"Escape": "esc", "return": "enter", "PageDown": "pgdown", " ": "space", "space": "space",
		"opt+x": "alt+x", "alt+ctrl+x": "ctrl+alt+x", "shift+tab": "shift+tab", "+": "+", "ctrl++": "ctrl++",
		"kj": "kj",
	}
	for in, want := range ok {
		if got, err := NormalizeKey(in); err != nil || got != want {
			t.Errorf("NormalizeKey(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "cmd+c", "ctrl+kj", "abc", "shift+1", "ctrl+shift+p", "shift+enter"} {
		if got, err := NormalizeKey(in); err == nil {
			t.Errorf("NormalizeKey(%q) = %q, want an error", in, got)
		}
	}
}

func TestResolveKeys(t *testing.T) {
	b, err := ResolveKeys(map[string]KeyList{"preview": {"p"}, "normal": {"Escape", "jk"}, "pin": {}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(b["preview"], []string{"p"}) || !slices.Equal(b["normal"], []string{"esc", "jk"}) || len(b["pin"]) != 0 {
		t.Fatalf("bindings: preview %v normal %v pin %v", b["preview"], b["normal"], b["pin"])
	}
	if !slices.Equal(b["copy"], DefaultKeys["copy"]) {
		t.Fatalf("copy lost its default: %v", b["copy"])
	}

	// Problems keep the default for that command and are all reported.
	b, err = ResolveKeys(map[string]KeyList{"bogus": {"x"}, "copy": {"cmd+c"}, "pin": {"jk"}, "delete": {"y"}})
	if err == nil {
		t.Fatal("want an error")
	}
	for _, s := range []string{`unknown command "bogus"`, "copy:", "only normal takes a sequence", `"y" is both copy and delete`} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q lacks %q", err, s)
		}
	}
	if !slices.Equal(b["copy"], DefaultKeys["copy"]) || !slices.Equal(b["pin"], DefaultKeys["pin"]) {
		t.Fatalf("bad entries should keep defaults: copy %v pin %v", b["copy"], b["pin"])
	}
}

func TestDefaultKeysDontClash(t *testing.T) {
	if _, err := ResolveKeys(nil); err != nil {
		t.Fatal(err)
	}
}

func TestLoadKeys(t *testing.T) {
	d := t.TempDir()
	t.Setenv("CLIPTUI_CONFIG_DIR", d)
	toml := "[keys]\npreview = \"p\"\nnormal = [\"esc\", \"jk\"]\n"
	if err := os.WriteFile(filepath.Join(d, "actions.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Bindings["preview"], []string{"p"}) || !slices.Equal(cfg.Bindings["normal"], []string{"esc", "jk"}) {
		t.Fatalf("bindings: %v", cfg.Bindings)
	}
}
