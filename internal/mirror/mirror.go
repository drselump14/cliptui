// Package mirror writes each clip out as small, discrete files under
// iCloud Drive, so a future iPhone companion app has something to read.
//
// It deliberately does not put the sqlite db itself in iCloud Drive: a
// live-written db file syncing mid-write is a known way to corrupt it.
// Instead each clip becomes one small JSON file (plus a PNG for images),
// written to a temp path and renamed into place, so iCloud only ever sees
// whole, finished files.
package mirror

import (
	"encoding/json"
	"os"
	"path/filepath"

	"cliptui/internal/store"
)

func dir() string {
	if d := os.Getenv("CLIPTUI_ICLOUD_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Mobile Documents", "com~apple~CloudDocs", "cliptui", "items")
}

// Available reports whether the iCloud Drive container exists, so callers
// can skip mirroring gracefully (e.g. iCloud Drive turned off) instead of
// failing the whole clip save.
func Available() bool {
	if os.Getenv("CLIPTUI_ICLOUD_DIR") != "" {
		return true // explicit override, e.g. tests: dir() creates it
	}
	home, _ := os.UserHomeDir()
	_, err := os.Stat(filepath.Join(home, "Library", "Mobile Documents"))
	return err == nil
}

type record struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Text      string `json:"text,omitempty"`
	Image     string `json:"image,omitempty"` // sibling filename, for images
	Pinned    bool   `json:"pinned"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

// Write mirrors one clip. For images it also copies the PNG blob
// alongside the JSON record.
func Write(c store.Clip) error {
	d := dir()
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}

	rec := record{
		ID:        c.ID,
		Kind:      string(c.Kind),
		Text:      c.Text,
		Pinned:    c.Pinned,
		CreatedAt: c.CreatedAt.Unix(),
		UpdatedAt: c.UpdatedAt.Unix(),
	}
	if c.Kind == store.KindImage && c.ImagePath != "" {
		rec.Image = c.ID + ".png"
		if err := atomicCopy(c.ImagePath, filepath.Join(d, rec.Image)); err != nil {
			return err
		}
	}

	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(d, c.ID+".json"), b)
}

// Remove deletes a clip's mirrored files (called when the clip is deleted
// or unpinned-and-trimmed locally, so the iCloud copy doesn't outlive it).
func Remove(id string) {
	d := dir()
	os.Remove(filepath.Join(d, id+".json"))
	os.Remove(filepath.Join(d, id+".png"))
}

func atomicWrite(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func atomicCopy(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return atomicWrite(dst, data)
}
