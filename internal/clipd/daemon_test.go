package clipd

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"cliptui/internal/config"
	"cliptui/internal/store"
)

// Expired images lose their file too, but only files in the daemon's own
// images folder.
func TestExpireRemovesOwnImages(t *testing.T) {
	t.Setenv("CLIPTUI_ICLOUD_DIR", t.TempDir())
	dir := t.TempDir()
	imagesDir := filepath.Join(dir, "images")
	if err := os.MkdirAll(imagesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	own := filepath.Join(imagesDir, "a.png")
	elsewhere := filepath.Join(dir, "b.png")
	for _, p := range []string{own, elsewhere} {
		if err := os.WriteFile(p, []byte("png"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-30 * 24 * time.Hour)
	for _, p := range []string{own, elsewhere} {
		if _, err := st.Import(store.KindImage, "", p, "i:"+p, old); err != nil {
			t.Fatal(err)
		}
	}

	keep, _ := config.Config{}.Retention() // images: 7 days
	New(st, imagesDir, keep).expire()

	if clips, _ := st.List(); len(clips) != 0 {
		t.Fatalf("%d clips left, want 0", len(clips))
	}
	if _, err := os.Stat(own); !os.IsNotExist(err) {
		t.Error("the daemon's own image file wasn't removed")
	}
	if _, err := os.Stat(elsewhere); err != nil {
		t.Error("an image file outside the images folder was removed")
	}
}
