// Package paths centralizes cliptui's on-disk locations.
package paths

import (
	"os"
	"path/filepath"
)

func DataDir() string {
	if d := os.Getenv("CLIPTUI_DATA_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "cliptui")
}

func DBPath() string    { return filepath.Join(DataDir(), "history.db") }
func ImagesDir() string { return filepath.Join(DataDir(), "images") }
func LogPath() string   { return filepath.Join(DataDir(), "daemon.log") }

// PreviewSocket is where the macOS panel app listens for the terminal
// UI's native preview requests. $CLIPTUI_PREVIEW_SOCK overrides it (a
// unix socket path must stay under ~104 bytes).
func PreviewSocket() string {
	if p := os.Getenv("CLIPTUI_PREVIEW_SOCK"); p != "" {
		return p
	}
	return filepath.Join(DataDir(), "preview.sock")
}
