// Package clipd is the background daemon: it watches the system
// clipboard and persists every text or image copy into the store.
package clipd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"golang.design/x/clipboard"

	"cliptui/internal/config"
	"cliptui/internal/mirror"
	"cliptui/internal/rules"
	"cliptui/internal/securecopy"
	"cliptui/internal/store"
)

// expireEvery is how often old clips are expired when nothing is copied
// (they also are after every save).
const expireEvery = time.Hour

type Daemon struct {
	st        *store.Store
	imagesDir string
	keep      config.Retention
	mirror    bool

	// PauseFile, if set, is where `cliptui secure-copy` asks the daemon
	// to skip changes for a moment (see securecopy.Pause).
	PauseFile string
	// Rules, if set, gives the current rules: a rule's on_copy runs when
	// a text clip it matches is copied for the first time.
	Rules func() *rules.Set

	hookBusy    atomic.Bool
	hookTimeout time.Duration
	mu          sync.Mutex
	lastHookOut string
	// The clipboard as on_copy sees it; tests swap these.
	readText  func() string
	writeText func(string) error
}

func New(st *store.Store, imagesDir string, keep config.Retention) *Daemon {
	return &Daemon{
		st: st, imagesDir: imagesDir, keep: keep, mirror: mirror.Available(),
		hookTimeout: hookTimeout, readText: clipboardText, writeText: setClipboardText,
	}
}

// Run watches the clipboard until ctx is canceled.
func (d *Daemon) Run(ctx context.Context) error {
	if err := clipboard.Init(); err != nil {
		return err
	}
	if err := os.MkdirAll(d.imagesDir, 0o755); err != nil {
		return err
	}

	d.expire()
	tick := time.NewTicker(expireEvery)
	defer tick.Stop()
	changes := clipboard.Watch(ctx, clipboard.FmtText, clipboard.FmtImage)
	for {
		select {
		case <-tick.C:
			d.expire()
		case data, ok := <-changes:
			if !ok {
				return ctx.Err()
			}
			if data.Sensitive || len(data.Bytes) == 0 {
				continue
			}
			if d.PauseFile != "" && securecopy.Paused(d.PauseFile, time.Now()) {
				log.Printf("cliptui: skipped a copy (secure-copy)")
				continue
			}
			var err error
			switch data.Format {
			case clipboard.FmtText:
				if d.keep.Text.Record {
					err = d.saveText(string(data.Bytes))
				}
			case clipboard.FmtImage:
				if d.keep.Images.Record {
					err = d.saveImage(data.Bytes)
				}
			}
			if err != nil {
				log.Printf("cliptui: %v", err)
			}
		}
	}
}

// expire deletes unpinned clips past their kind's keep_* age, then any
// beyond history_keep, with their mirror entries and image files.
func (d *Daemon) expire() {
	now := time.Now()
	var gone []store.Clip
	for _, k := range []struct {
		kind store.Kind
		keep config.Keep
	}{{store.KindText, d.keep.Text}, {store.KindImage, d.keep.Images}} {
		if !k.keep.Expires() {
			continue
		}
		cs, err := d.st.Expire(k.kind, now.Add(-k.keep.For))
		if err != nil {
			log.Printf("cliptui: expire %s: %v", k.kind, err)
		}
		gone = append(gone, cs...)
	}
	if d.keep.Max > 0 {
		cs, err := d.st.Trim(d.keep.Max)
		if err != nil {
			log.Printf("cliptui: trim: %v", err)
		}
		gone = append(gone, cs...)
	}
	for _, c := range gone {
		if d.mirror {
			mirror.Remove(c.ID)
		}
		// Only images this daemon stored: never a file elsewhere.
		if c.Kind == store.KindImage && filepath.Dir(c.ImagePath) == filepath.Clean(d.imagesDir) {
			_ = os.Remove(c.ImagePath)
		}
	}
	if len(gone) > 0 {
		log.Printf("cliptui: expired %d clip(s)", len(gone))
	}
}

func (d *Daemon) saveText(text string) error {
	hash := store.HashText(text)
	existed, err := d.st.Exists(hash)
	if err != nil {
		return err
	}
	id, err := d.st.Upsert(store.KindText, text, "", hash)
	if err != nil {
		return err
	}
	if !existed && d.Rules != nil {
		if c, err := d.st.Get(id); err == nil {
			if r, ok := d.hookFor(c); ok {
				d.expire()
				go d.runHook(r, c) // mirrors the clip when it's done
				return nil
			}
		}
	}
	return d.afterSave(id)
}

func (d *Daemon) saveImage(png []byte) error {
	sum := sha256.Sum256(png)
	hash := "i:" + hex.EncodeToString(sum[:])
	path := filepath.Join(d.imagesDir, hex.EncodeToString(sum[:])+".png")

	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.WriteFile(path, png, 0o644); err != nil {
			return err
		}
	}

	id, err := d.st.Upsert(store.KindImage, "", path, hash)
	if err != nil {
		return err
	}
	return d.afterSave(id)
}

func (d *Daemon) afterSave(id string) error {
	d.expire()
	if !d.mirror {
		return nil
	}
	c, err := d.st.Get(id)
	if err != nil {
		return err
	}
	return mirror.Write(c)
}
