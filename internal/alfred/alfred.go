// Package alfred imports Alfred's clipboard history into the cliptui store.
//
// Alfred keeps it in a sqlite db (table clipboard: item, ts, app, apppath,
// dataType, dataHash). dataType 0 is text (item holds it), 1 is an image
// (dataHash names a TIFF in clipboard.alfdb.data/), 2 is a list of copied
// files, which cliptui has no kind for and skips. ts is seconds since
// 2001-01-01, Apple's reference date.
package alfred

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/image/tiff"
	_ "modernc.org/sqlite"

	"cliptui/internal/store"
)

// macOS CFAbsoluteTime epoch: 2001-01-01 00:00:00 UTC
var cfEpoch = time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)

const (
	typeText  = 0
	typeImage = 1
	typeFiles = 2
)

func DBPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Application Support", "Alfred", "Databases", "clipboard.alfdb")
}

type Result struct {
	Added        int // new rows in the cliptui store
	Duplicates   int // already in cliptui (same content)
	SkippedFiles int // file-list copies (no cliptui equivalent)
	SkippedOld   int // beyond the newest `limit` items, or older than keep_*
	Failed       int // images that couldn't be read or converted
}

type row struct {
	item     string
	ts       float64
	dataType int
	dataHash string
}

// Import copies the newest limit (0: all) text and image clips that keeps
// accepts from Alfred's history at dbPath into st, converting images to
// PNG under imagesDir.
// Alfred's db is opened read-only and never modified. onAdd, if set, is
// called with each newly stored clip's id (the caller mirrors it).
func Import(st *store.Store, dbPath, imagesDir string, limit int,
	keeps func(store.Kind, time.Time) bool, onAdd func(id string)) (Result, error) {
	var res Result
	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro&_pragma=busy_timeout(3000)")
	if err != nil {
		return res, fmt.Errorf("open alfred db: %w", err)
	}
	defer db.Close()

	rows, err := db.Query(`SELECT item, ts, dataType, COALESCE(dataHash, '') FROM clipboard ORDER BY ts DESC`)
	if err != nil {
		return res, fmt.Errorf("query alfred db: %w", err)
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.item, &r.ts, &r.dataType, &r.dataHash); err != nil {
			rows.Close()
			return res, err
		}
		all = append(all, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}

	if err := os.MkdirAll(imagesDir, 0o755); err != nil {
		return res, err
	}
	dataDir := dbPath + ".data"
	taken := 0
	for _, r := range all {
		if r.dataType == typeFiles {
			res.SkippedFiles++
			continue
		}
		if r.dataType != typeText && r.dataType != typeImage {
			continue
		}
		ts := cfEpoch.Add(time.Duration(r.ts * float64(time.Second)))
		kind := store.KindText
		if r.dataType == typeImage {
			kind = store.KindImage
		}
		if (limit > 0 && taken >= limit) || (keeps != nil && !keeps(kind, ts)) {
			res.SkippedOld++
			continue
		}
		taken++

		var id string
		switch r.dataType {
		case typeText:
			if r.item == "" {
				continue
			}
			id, err = st.Import(store.KindText, r.item, "", store.HashText(r.item), ts)
		case typeImage:
			var path, hash string
			path, hash, err = convertImage(filepath.Join(dataDir, r.dataHash), imagesDir)
			if err != nil {
				res.Failed++
				continue
			}
			id, err = st.Import(store.KindImage, "", path, hash, ts)
		}
		if err != nil {
			return res, err
		}
		if id == "" {
			res.Duplicates++
			continue
		}
		res.Added++
		if onAdd != nil {
			onAdd(id)
		}
	}
	return res, nil
}

// convertImage turns one of Alfred's TIFFs into a PNG blob in imagesDir,
// named and hashed the same way the daemon names images it records.
func convertImage(src, imagesDir string) (path, hash string, err error) {
	f, err := os.Open(src)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	img, err := tiff.Decode(f)
	if err != nil {
		return "", "", fmt.Errorf("decode %s: %w", filepath.Base(src), err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(buf.Bytes())
	name := hex.EncodeToString(sum[:])
	path = filepath.Join(imagesDir, name+".png")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			return "", "", err
		}
	}
	return path, "i:" + name, nil
}
