// Package wire is the JSON shape of a clip that cliptui hands to the
// macOS panel app: from `cliptui list` / `pin`, and over the native
// preview socket. It carries what the first matching rule decided, so
// the panel never re-implements rules.
package wire

import (
	"cliptui/internal/rules"
	"cliptui/internal/store"
)

type Clip struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	ImagePath string `json:"image_path"`
	Pinned    bool   `json:"pinned"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
	CopyCount int    `json:"copy_count"`

	// From the first rule that matched (see internal/rules).
	Rule    string `json:"rule"`    // its name, "" if none
	Masked  bool   `json:"masked"`  // show Display, never Text
	Display string `json:"display"` // what to show for a masked clip
	Preview string `json:"preview"` // "text" or "html"
	Fetch   bool   `json:"fetch"`   // the preview comes from `cliptui preview ID`
}

// FromClip converts c, applying the first rule in rs that matches it.
func FromClip(c store.Clip, rs *rules.Set) Clip {
	j := Clip{
		ID: c.ID, Kind: string(c.Kind), Text: c.Text, ImagePath: c.ImagePath,
		Pinned: c.Pinned, CreatedAt: c.CreatedAt.Unix(), UpdatedAt: c.UpdatedAt.Unix(),
		CopyCount: c.CopyCount, Preview: "text",
	}
	if r, ok := rs.Match(c); ok {
		j.Rule = r.Name
		j.Masked = r.Mask
		if r.Mask {
			j.Display = rules.Masked(r, c.Text)
		}
		if r.Preview == "html" {
			j.Preview = "html"
		}
		j.Fetch = r.PreviewCmd != ""
	}
	return j
}
