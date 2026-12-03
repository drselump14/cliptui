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

	"golang.design/x/clipboard"

	"cliptui/internal/mirror"
	"cliptui/internal/store"
)

type Daemon struct {
	st        *store.Store
	imagesDir string
	keep      int
	mirror    bool
}

func New(st *store.Store, imagesDir string, keep int) *Daemon {
	return &Daemon{st: st, imagesDir: imagesDir, keep: keep, mirror: mirror.Available()}
}

// Run watches the clipboard until ctx is canceled.
func (d *Daemon) Run(ctx context.Context) error {
	if err := clipboard.Init(); err != nil {
		return err
	}
	if err := os.MkdirAll(d.imagesDir, 0o755); err != nil {
		return err
	}

	changes := clipboard.Watch(ctx, clipboard.FmtText, clipboard.FmtImage)
	for data := range changes {
		if data.Sensitive || len(data.Bytes) == 0 {
			continue
		}
		var err error
		switch data.Format {
		case clipboard.FmtText:
			err = d.saveText(string(data.Bytes))
		case clipboard.FmtImage:
			err = d.saveImage(data.Bytes)
		}
		if err != nil {
			log.Printf("cliptui: %v", err)
		}
	}
	return ctx.Err()
}

func (d *Daemon) saveText(text string) error {
	hash := store.HashText(text)
	id, err := d.st.Upsert(store.KindText, text, "", hash)
	if err != nil {
		return err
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
	if err := d.st.Trim(d.keep); err != nil {
		log.Printf("cliptui: trim: %v", err)
	}
	if !d.mirror {
		return nil
	}
	c, err := d.st.Get(id)
	if err != nil {
		return err
	}
	return mirror.Write(c)
}
