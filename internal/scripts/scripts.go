// Package scripts holds the helper scripts that ship inside the cliptui
// binary, for actions and on_copy hooks to run as
// `cliptui script NAME` instead of keeping copies in ~/.config/cliptui.
package scripts

import (
	"embed"
	"sort"
	"strings"
)

//go:embed *.sh
var files embed.FS

// Names lists the bundled scripts: their file names without ".sh".
func Names() []string {
	entries, _ := files.ReadDir(".")
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, strings.TrimSuffix(e.Name(), ".sh"))
	}
	sort.Strings(names)
	return names
}

// Source returns the named script's text; ok is false if there's none.
func Source(name string) (src string, ok bool) {
	if name == "" || strings.ContainsAny(name, "/.") {
		return "", false
	}
	b, err := files.ReadFile(name + ".sh")
	if err != nil {
		return "", false
	}
	return string(b), true
}

// Summary is a script's one-line description: its first comment line
// after the shebang.
func Summary(src string) string {
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(line, "#!") {
			continue
		}
		if s, ok := strings.CutPrefix(line, "#"); ok {
			if s = strings.TrimSpace(s); s != "" {
				return s
			}
			continue
		}
		break
	}
	return ""
}
