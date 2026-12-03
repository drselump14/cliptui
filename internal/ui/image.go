package ui

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/unix"
)

type rect struct{ w, h, l, t int }

type imageDoneMsg struct{}

// kitty graphics protocol commands. q=2 means kitty never replies, so
// nothing lands in the TUI's input stream.
const (
	kittyClearAll = "\x1b_Ga=d,d=A,q=2\x1b\\"
	// One placement from a PNG file that kitty reads and decodes itself;
	// C=1 leaves the cursor where it was.
	kittyPlaceFmt = "\x1b_Ga=T,f=100,t=f,q=2,C=1,c=%d,r=%d;%s\x1b\\"
)

// imager draws the image preview, best-effort.
//
// It started out shelling to `kitten icat --place ... --transfer-mode=file`
// on every selection change, but icat decodes and resizes the PNG itself
// before sending raw pixels: 1.5-4s for a retina screenshot, which made
// the TUI lag badly after landing on an image. Instead this sends kitty the
// PNG's path (f=100,t=f) and lets kitty decode it natively, sized to fit
// with the aspect ratio worked out from the PNG header and the cell size
// in pixels. The bytes go out in one write, wrapped in save/restore-cursor
// so Bubble Tea's renderer (which moves the cursor relatively) doesn't
// lose its place.
type imager struct {
	enabled bool
	latest  atomic.Uint64 // newest requested round; older ones are skipped
}

func newImager() *imager {
	// Only in a plain kitty window: inside tmux placements land in the
	// wrong pane and can't be cleared.
	kitty := os.Getenv("KITTY_WINDOW_ID") != "" || os.Getenv("TERM") == "xterm-kitty"
	return &imager{enabled: kitty && os.Getenv("TMUX") == ""}
}

// show returns a Cmd that clears whatever image is displayed and, if path
// is set, places that image in r. The short delay lets Bubble Tea flush
// the frame for the new selection first, and coalesces fast j/k scrolling
// into one placement for wherever the cursor stops.
func (im *imager) show(path string, r rect, cols, rows int) tea.Cmd {
	if !im.enabled {
		return nil
	}
	seq := im.latest.Add(1)
	return tea.Tick(30*time.Millisecond, func(time.Time) tea.Msg {
		if im.latest.Load() != seq {
			return imageDoneMsg{}
		}
		out := kittyClearAll
		if path != "" {
			if place, ok := placement(path, r, cols, rows); ok {
				out += place
			}
		}
		os.Stdout.WriteString(ansi.SaveCursor + out + ansi.RestoreCursor)
		return imageDoneMsg{}
	})
}

// placement fits the image into r (scaling up or down, keeping its aspect
// ratio), centers it horizontally, and returns the escapes that draw it.
func placement(path string, r rect, cols, rows int) (string, bool) {
	iw, ih, ok := imageSize(path)
	if !ok || iw == 0 || ih == 0 || cols == 0 || rows == 0 {
		return "", false
	}
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Xpixel == 0 || ws.Ypixel == 0 {
		return "", false
	}
	cellW := float64(ws.Xpixel) / float64(cols)
	cellH := float64(ws.Ypixel) / float64(rows)

	scale := min(float64(r.w)*cellW/float64(iw), float64(r.h)*cellH/float64(ih))
	c := max(1, min(r.w, int(float64(iw)*scale/cellW+0.5)))
	h := max(1, min(r.h, int(float64(ih)*scale/cellH+0.5)))
	left := r.l + (r.w-c)/2

	move := fmt.Sprintf("\x1b[%d;%dH", r.t+1, left+1) // CUP is 1-based
	payload := base64.StdEncoding.EncodeToString([]byte(path))
	return move + fmt.Sprintf(kittyPlaceFmt, c, h, payload), true
}

// kittenPath finds kitten even when launched with a minimal PATH.
func kittenPath() string {
	if p, err := exec.LookPath("kitten"); err == nil {
		return p
	}
	for _, p := range []string{"/opt/homebrew/bin/kitten", "/Applications/kitty.app/Contents/MacOS/kitten"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "kitten"
}

func truncateWidth(s string, w int) string {
	return ansi.Truncate(s, w, "…")
}
