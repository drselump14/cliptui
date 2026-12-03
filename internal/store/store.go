// Package store holds the sqlite-backed clipboard history.
package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

type Kind string

const (
	KindText  Kind = "text"
	KindImage Kind = "image"
)

type Clip struct {
	ID        string
	Kind      Kind
	Text      string // text content, or empty for images
	ImagePath string // path to PNG blob, set for images
	Hash      string
	Pinned    bool
	CreatedAt time.Time
	UpdatedAt time.Time
	CopyCount int
}

// Preview is what the list and the right-hand pane show: text as-is,
// images as their path.
func (c Clip) Preview() string {
	if c.Kind == KindImage {
		return c.ImagePath
	}
	return c.Text
}

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

const schema = `
CREATE TABLE IF NOT EXISTS clips (
	id         TEXT PRIMARY KEY,
	kind       TEXT NOT NULL,
	text       TEXT NOT NULL DEFAULT '',
	image_path TEXT NOT NULL DEFAULT '',
	hash       TEXT NOT NULL UNIQUE,
	pinned     INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	copy_count INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS idx_clips_order ON clips(pinned DESC, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_clips_updated ON clips(updated_at DESC);
`

func HashText(text string) string {
	h := sha256.Sum256([]byte("t:" + text))
	return hex.EncodeToString(h[:])
}

func HashBytes(prefix string, b []byte) string {
	h := sha256.Sum256(b)
	return prefix + ":" + hex.EncodeToString(h[:])
}

// Upsert inserts a new clip, or — when its hash already exists — bumps that
// row's updated_at and copy_count instead of creating a duplicate. Returns
// the row's id either way.
func (s *Store) Upsert(kind Kind, text, imagePath, hash string) (string, error) {
	now := time.Now().Unix()

	var existing string
	err := s.db.QueryRow(`SELECT id FROM clips WHERE hash = ?`, hash).Scan(&existing)
	if err == nil {
		_, err = s.db.Exec(`UPDATE clips SET updated_at = ?, copy_count = copy_count + 1 WHERE id = ?`, now, existing)
		return existing, err
	}
	if err != sql.ErrNoRows {
		return "", err
	}

	id := uuid.NewString()
	_, err = s.db.Exec(
		`INSERT INTO clips (id, kind, text, image_path, hash, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, string(kind), text, imagePath, hash, now, now,
	)
	return id, err
}

// Exists reports whether a clip with this hash is stored.
func (s *Store) Exists(hash string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM clips WHERE hash = ?`, hash).Scan(&n)
	return n > 0, err
}

// Import inserts a clip copied at ts (from another clipboard manager's
// history), keeping that time as its created/updated time. A clip whose
// hash is already stored is left alone, so importing twice is harmless.
// Returns the new row's id, or "" when it was already there.
func (s *Store) Import(kind Kind, text, imagePath, hash string, ts time.Time) (string, error) {
	id := uuid.NewString()
	res, err := s.db.Exec(
		`INSERT OR IGNORE INTO clips (id, kind, text, image_path, hash, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, string(kind), text, imagePath, hash, ts.Unix(), ts.Unix(),
	)
	if err != nil {
		return "", err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return "", err
	}
	return id, nil
}

const clipCols = `id, kind, text, image_path, hash, pinned, created_at, updated_at, copy_count`

// Expire deletes unpinned clips of kind last copied before cutoff and
// returns them, so the caller can drop their mirror entries and images.
func (s *Store) Expire(kind Kind, cutoff time.Time) ([]Clip, error) {
	return s.deleteWhere(`pinned = 0 AND kind = ? AND updated_at < ?`, string(kind), cutoff.Unix())
}

// Trim deletes unpinned clips beyond the newest keep and returns them.
func (s *Store) Trim(keep int) ([]Clip, error) {
	return s.deleteWhere(`pinned = 0 AND id NOT IN (
		SELECT id FROM clips WHERE pinned = 0 ORDER BY updated_at DESC LIMIT ?)`, keep)
}

// ClearSince deletes unpinned clips last copied at or after since and
// returns them (a zero since clears every unpinned clip). Like Alfred's
// "clear last 5 minutes": undo a burst of copies you didn't want kept.
func (s *Store) ClearSince(since time.Time) ([]Clip, error) {
	if since.IsZero() {
		return s.deleteWhere(`pinned = 0`)
	}
	return s.deleteWhere(`pinned = 0 AND updated_at >= ?`, since.Unix())
}

// deleteWhere deletes the rows matching where (in one transaction) and
// returns what they were.
func (s *Store) deleteWhere(where string, args ...any) ([]Clip, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT `+clipCols+` FROM clips WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	gone, err := scanAll(rows)
	rows.Close()
	if err != nil || len(gone) == 0 {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM clips WHERE `+where, args...); err != nil {
		return nil, err
	}
	return gone, tx.Commit()
}

func (s *Store) List() ([]Clip, error) {
	rows, err := s.db.Query(`
		SELECT id, kind, text, image_path, hash, pinned, created_at, updated_at, copy_count
		FROM clips ORDER BY updated_at DESC, rowid DESC`) // newest first; pinning doesn't move a clip
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAll(rows)
}

func scanAll(rows *sql.Rows) ([]Clip, error) {
	var out []Clip
	for rows.Next() {
		var c Clip
		var kind string
		var pinned int
		var created, updated int64
		if err := rows.Scan(&c.ID, &kind, &c.Text, &c.ImagePath, &c.Hash, &pinned, &created, &updated, &c.CopyCount); err != nil {
			return nil, err
		}
		c.Kind = Kind(kind)
		c.Pinned = pinned != 0
		c.CreatedAt = time.Unix(created, 0)
		c.UpdatedAt = time.Unix(updated, 0)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) TogglePin(id string) error {
	_, err := s.db.Exec(`UPDATE clips SET pinned = 1 - pinned WHERE id = ?`, id)
	return err
}

func (s *Store) Delete(id string) error {
	_, err := s.db.Exec(`DELETE FROM clips WHERE id = ?`, id)
	return err
}

func (s *Store) Get(id string) (Clip, error) {
	row := s.db.QueryRow(`
		SELECT id, kind, text, image_path, hash, pinned, created_at, updated_at, copy_count
		FROM clips WHERE id = ?`, id)
	var c Clip
	var kind string
	var pinned int
	var created, updated int64
	err := row.Scan(&c.ID, &kind, &c.Text, &c.ImagePath, &c.Hash, &pinned, &created, &updated, &c.CopyCount)
	if err != nil {
		return c, fmt.Errorf("get %s: %w", id, err)
	}
	c.Kind = Kind(kind)
	c.Pinned = pinned != 0
	c.CreatedAt = time.Unix(created, 0)
	c.UpdatedAt = time.Unix(updated, 0)
	return c, nil
}
