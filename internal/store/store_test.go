package store

import (
	"path/filepath"
	"sort"
	"testing"
	"time"
)

func TestExpire(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	add := func(kind Kind, s string, age time.Duration) string {
		id, err := st.Import(kind, s, "", HashText(string(kind)+s), now.Add(-age))
		if err != nil || id == "" {
			t.Fatalf("import %q: %v", s, err)
		}
		return id
	}
	add(KindText, "old text", 100*24*time.Hour)
	add(KindText, "new text", time.Hour)
	pinned := add(KindText, "old pinned", 200*24*time.Hour)
	if err := st.TogglePin(pinned); err != nil {
		t.Fatal(err)
	}
	add(KindImage, "old image", 10*24*time.Hour)

	gone, err := st.Expire(KindText, now.Add(-90*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(gone) != 1 || gone[0].Text != "old text" {
		t.Fatalf("expired %+v, want only \"old text\"", gone)
	}
	var left []string
	clips, _ := st.List()
	for _, c := range clips {
		left = append(left, c.Text)
	}
	sort.Strings(left)
	want := []string{"new text", "old image", "old pinned"}
	if len(left) != 3 || left[0] != want[0] || left[1] != want[1] || left[2] != want[2] {
		t.Fatalf("left %v, want %v", left, want)
	}
	if gone, _ := st.Expire(KindText, now.Add(-90*24*time.Hour)); len(gone) != 0 {
		t.Fatalf("second expire deleted %d", len(gone))
	}
}

func TestTrimReturnsDeleted(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	for i, s := range []string{"a", "b", "c"} {
		if _, err := st.Import(KindText, s, "", HashText(s), now.Add(-time.Duration(3-i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	gone, err := st.Trim(2)
	if err != nil || len(gone) != 1 || gone[0].Text != "a" {
		t.Fatalf("trim: %+v, %v; want the oldest, \"a\"", gone, err)
	}
}

func TestClearSince(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	add := func(s string, age time.Duration) string {
		id, err := st.Import(KindText, s, "", HashText(s), now.Add(-age))
		if err != nil || id == "" {
			t.Fatalf("import %q: %v", s, err)
		}
		return id
	}
	add("just now", time.Minute)
	add("an hour ago", time.Hour)
	pinned := add("pinned now", 2*time.Minute)
	if err := st.TogglePin(pinned); err != nil {
		t.Fatal(err)
	}

	gone, err := st.ClearSince(now.Add(-5 * time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(gone) != 1 || gone[0].Text != "just now" {
		t.Fatalf("cleared %+v, want only \"just now\"", gone)
	}
	// zero time: every unpinned clip, never the pinned one
	if gone, _ := st.ClearSince(time.Time{}); len(gone) != 1 || gone[0].Text != "an hour ago" {
		t.Fatalf("clear all removed %+v", gone)
	}
	if clips, _ := st.List(); len(clips) != 1 || !clips[0].Pinned {
		t.Fatalf("left %+v, want only the pinned clip", clips)
	}
}
