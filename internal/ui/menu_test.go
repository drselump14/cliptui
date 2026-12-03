package ui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"cliptui/internal/config"
	"cliptui/internal/store"
)

func newTestModel(t *testing.T, cfg config.Config, texts ...string) (Model, *store.Store) {
	t.Helper()
	t.Setenv("CLIPTUI_ICLOUD_DIR", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for _, s := range texts {
		if _, err := st.Upsert(store.KindText, s, "", store.HashText(s)); err != nil {
			t.Fatal(err)
		}
	}
	m, err := New(context.Background(), st, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	return drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 30}), st
}

// selectText moves the cursor to the clip whose text is s.
func selectText(t *testing.T, m Model, s string) Model {
	t.Helper()
	m = drive(t, m, keyMsg("g"))
	for i := 0; i < 20; i++ {
		if c, ok := m.selected(); ok && c.Text == s {
			return m
		}
		m = drive(t, m, keyMsg("j"))
	}
	t.Fatalf("no clip %q", s)
	return m
}

func menuTitles(m Model) []string {
	var out []string
	for _, e := range m.menu {
		out = append(out, e.title)
	}
	return out
}

// l opens the menu with what fits the clip; j/l runs an entry; h closes.
func TestActionsMenu(t *testing.T) {
	cfg := config.Config{Actions: []config.Action{
		{Name: "only urls", Cmd: "true", Rule: "url"},
		{Name: "only images", Cmd: "true", When: "image"},
		{Key: "w", Name: "shout", Cmd: "printf %s {{text}} | tr a-z A-Z", Output: "copy"},
	}}
	m, st := newTestModel(t, cfg, "plain words", "https://example.com/x")

	m = selectText(t, m, "https://example.com/x")
	m = drive(t, m, keyMsg("l"))
	got := strings.Join(menuTitles(m), ",")
	want := "Paste,Copy,Open in browser,only urls,shout  → copy,Toggle preview,Pin,Delete"
	if got != want {
		t.Fatalf("url clip menu:\n got %s\nwant %s", got, want)
	}
	m = drive(t, m, keyMsg("h"))
	if m.menu != nil {
		t.Fatal("h should close the menu")
	}

	// "plain words": no URL entries. Then run Pin (j×4, l).
	m = selectText(t, m, "plain words")
	m = drive(t, m, keyMsg("l"))
	if strings.Contains(strings.Join(menuTitles(m), ","), "browser") {
		t.Fatalf("plain text clip got a URL entry: %v", menuTitles(m))
	}
	for i := 0; i < 4; i++ {
		m = drive(t, m, keyMsg("j"))
	}
	if m.menu[m.menuSel].title != "Pin" {
		t.Fatalf("selected %q, want Pin", m.menu[m.menuSel].title)
	}
	order := func() (ids []string) {
		clips, _ := st.List()
		for _, c := range clips {
			ids = append(ids, c.ID)
		}
		return ids
	}
	beforePin := strings.Join(order(), ",")
	m = drive(t, m, keyMsg("l"))
	if m.menu != nil {
		t.Fatal("running an entry should close the menu")
	}
	// Pinned, and still where it was: pinning doesn't reorder.
	if got := strings.Join(order(), ","); got != beforePin {
		t.Fatalf("pinning reordered the list: %s -> %s", beforePin, got)
	}
	clips, _ := st.List()
	var pinned []string
	for _, c := range clips {
		if c.Pinned {
			pinned = append(pinned, c.Text)
		}
	}
	if len(pinned) != 1 || pinned[0] != "plain words" {
		t.Fatalf("want only \"plain words\" pinned, got %v", pinned)
	}
}

// An HTML clip previews as text; nothing is run or fetched for it.
func TestHTMLPreviewAsText(t *testing.T) {
	m, _ := newTestModel(t, config.Config{}, `<div><h1>Title &amp; more</h1><p>one<br>two</p><script>alert(1)</script><ul><li>a</li><li>b</li></ul></div>`)
	m = drive(t, m, keyMsg("p"))
	v := m.previewView()
	for _, s := range []string{"· html", "Title & more", "one", "two", "• a", "• b"} {
		if !strings.Contains(v, s) {
			t.Errorf("preview missing %q:\n%s", s, v)
		}
	}
	if strings.Contains(v, "alert") || strings.Contains(v, "<h1>") {
		t.Errorf("script or tags left in preview:\n%s", v)
	}
}

// A rule's preview_cmd output replaces the clip in the preview.
func TestPreviewCmd(t *testing.T) {
	cfg := config.Config{Rules: []config.Rule{{Name: "echo", Match: `^ping$`, PreviewCmd: "printf 'pong:%s' {{text}}"}}}
	m, _ := newTestModel(t, cfg, "ping")
	m = drive(t, m, keyMsg("p"))
	if v := m.previewView(); !strings.Contains(v, "pong:ping") || !strings.Contains(v, "· echo") {
		t.Fatalf("preview:\n%s", v)
	}
}

// o opens a URL clip (a command, not run here: it would open a browser);
// on other clips it does nothing, and a user action on o takes over.
func TestOpenURLKey(t *testing.T) {
	m, _ := newTestModel(t, config.Config{}, "https://example.com/x", "plain words")

	m = selectText(t, m, "https://example.com/x")
	if _, cmd := m.Update(keyMsg("o")); cmd == nil {
		t.Error("o on a URL clip: no open command")
	}
	m = drive(t, m, keyMsg("l"))
	var key string
	for _, e := range m.menu {
		if e.title == "Open in browser" {
			key = e.key
		}
	}
	if key != "o" {
		t.Errorf("menu Open in browser key = %q, want o", key)
	}
	m = drive(t, m, keyMsg("h"))

	m = selectText(t, m, "plain words")
	before, _ := m.selected()
	if _, cmd := m.Update(keyMsg("o")); cmd != nil {
		if msg := cmd(); msg != nil {
			if _, isOpen := msg.(actionDoneMsg); isOpen {
				t.Error("o on plain text ran an open")
			}
		}
	}
	if after, _ := m.selected(); after.ID != before.ID {
		t.Error("o on plain text moved the cursor")
	}

	user, _ := newTestModel(t, config.Config{Actions: []config.Action{{Key: "o", Name: "mine", Cmd: "true"}}}, "https://example.com/y")
	user = selectText(t, user, "https://example.com/y")
	_, cmd := user.Update(keyMsg("o"))
	if cmd == nil {
		t.Fatal("user action on o didn't run")
	}
	if msg, ok := cmd().(actionDoneMsg); !ok || msg.name != "mine" {
		t.Errorf("o ran %+v, want the user's action", msg)
	}
}
