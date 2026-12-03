package clipd

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"cliptui/internal/config"
	"cliptui/internal/rules"
	"cliptui/internal/store"
)

type fakeClipboard struct {
	mu     sync.Mutex
	text   string
	writes []string
}

func (f *fakeClipboard) read() string { f.mu.Lock(); defer f.mu.Unlock(); return f.text }
func (f *fakeClipboard) write(s string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.text = s
	f.writes = append(f.writes, s)
	return nil
}

func hookDaemon(t *testing.T, onCopy string) (*Daemon, *store.Store, *fakeClipboard) {
	t.Helper()
	t.Setenv("CLIPTUI_ICLOUD_DIR", t.TempDir())
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	rs, err := rules.New([]config.Rule{{Name: "secret", OnCopy: onCopy}}, true)
	if err != nil {
		t.Fatal(err)
	}
	cb := &fakeClipboard{}
	d := New(st, filepath.Join(dir, "images"), config.Retention{})
	d.Rules = func() *rules.Set { return rs }
	d.readText, d.writeText = cb.read, cb.write
	return d, st, cb
}

func waitHook(t *testing.T, d *Daemon) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for d.hookBusy.Load() {
		if time.Now().After(deadline) {
			t.Fatal("hook still running")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestOnCopyHook(t *testing.T) {
	got := filepath.Join(t.TempDir(), "stdin")
	d, st, cb := hookDaemon(t, `cat > '`+got+`'; printf 'op://vault/item/credential\n'`)
	key := "sk-" + strings.Repeat("a1B2", 8)

	cb.text = key
	if err := d.saveText(key); err != nil {
		t.Fatal(err)
	}
	waitHook(t, d)
	if b, _ := os.ReadFile(got); string(b) != key {
		t.Errorf("hook stdin = %q", b)
	}
	if len(cb.writes) != 1 || cb.writes[0] != "op://vault/item/credential" {
		t.Errorf("clipboard writes = %q", cb.writes)
	}

	// Copied again: already in history, so no second run.
	_ = os.Remove(got)
	if err := d.saveText(key); err != nil {
		t.Fatal(err)
	}
	waitHook(t, d)
	if _, err := os.Stat(got); err == nil {
		t.Error("hook ran again for a clip already in history")
	}

	// Plain text never runs it.
	if err := d.saveText("hello"); err != nil {
		t.Fatal(err)
	}
	waitHook(t, d)
	if _, err := os.Stat(got); err == nil {
		t.Error("hook ran for plain text")
	}
	if n, _ := st.Exists(store.HashText("hello")); !n {
		t.Error("plain text not stored")
	}
}

// If the user copied something else while the hook ran, its output
// doesn't overwrite that.
func TestOnCopyLeavesNewerClipboard(t *testing.T) {
	d, _, cb := hookDaemon(t, `printf 'op://ref'`)
	key := "sk-" + strings.Repeat("c3D4", 8)
	cb.text = "something newer"
	if err := d.saveText(key); err != nil {
		t.Fatal(err)
	}
	waitHook(t, d)
	if len(cb.writes) != 0 {
		t.Errorf("clipboard overwritten: %q", cb.writes)
	}
}

// A hook that deletes its clip (like saving it elsewhere) leaves no
// iCloud mirror entry behind.
func TestOnCopyDeleteSkipsMirror(t *testing.T) {
	mirrorDir := t.TempDir()
	// The hook takes a moment; meanwhile the clip is deleted, standing
	// in for the hook's own `cliptui delete "$CLIPTUI_ID"`.
	d, _, cb := hookDaemon(t, `sleep 0.2`)
	t.Setenv("CLIPTUI_ICLOUD_DIR", mirrorDir)
	d.mirror = true
	key := "sk-" + strings.Repeat("e5F6", 8)
	cb.text = key
	var c store.Clip
	if err := d.saveText(key); err != nil {
		t.Fatal(err)
	}
	cs, _ := d.st.List()
	for _, x := range cs {
		if x.Text == key {
			c = x
		}
	}
	if err := d.st.Delete(c.ID); err != nil {
		t.Fatal(err)
	}
	waitHook(t, d)
	if entries, _ := os.ReadDir(mirrorDir); len(entries) != 0 {
		t.Errorf("mirror has %d entries for a deleted clip", len(entries))
	}
}
