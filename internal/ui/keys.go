package ui

import (
	"strings"
	"time"

	"cliptui/internal/config"
)

// keymap is config.Bindings turned around: which command a key runs.
type keymap struct {
	normal map[string]string   // bubbletea key → command, in the list
	insert map[string]string   // bubbletea key → command, while typing a filter
	seqs   map[string]bool     // two-key sequences (bubbletea keys joined) for normal
	starts map[string]bool     // their first keys
	keys   map[string][]string // command → canonical keys, for labels
}

func newKeymap(b map[string][]string) *keymap {
	if b == nil {
		b, _ = config.ResolveKeys(nil)
	}
	km := &keymap{normal: map[string]string{}, insert: map[string]string{}, seqs: map[string]bool{}, starts: map[string]bool{}, keys: b}
	for cmd, ks := range b {
		if cmd == "normal" {
			continue
		}
		for _, k := range ks {
			km.normal[teaKey(k)] = cmd
		}
	}
	for _, cmd := range config.InsertCommands {
		for _, k := range b[cmd] {
			switch {
			case cmd == "normal" && config.IsSequence(k):
				r := []rune(k)
				km.seqs[string(r[0])+string(r[1])] = true
				km.starts[string(r[0])] = true
			case config.TypesText(k), config.EditsText(k):
			default:
				if _, taken := km.insert[teaKey(k)]; !taken { // InsertCommands' order decides
					km.insert[teaKey(k)] = cmd
				}
			}
		}
	}
	return km
}

// teaKey turns a canonical key (config.NormalizeKey) into bubbletea's
// KeyMsg.String() for it.
func teaKey(k string) string {
	if k == "space" {
		return " "
	}
	if strings.HasPrefix(k, "ctrl+alt+") {
		return "alt+ctrl+" + strings.TrimPrefix(k, "ctrl+alt+")
	}
	return k
}

// label is how the footer and the menu show cmd's key: its first plain
// character key if it has one, else its first key; "" if unbound.
func (km *keymap) label(cmd string) string {
	ks := km.keys[cmd]
	for _, k := range ks {
		if config.TypesText(k) && k != "space" {
			return k
		}
	}
	if len(ks) == 0 {
		return ""
	}
	return keyLabel(ks[0])
}

// keyLabel is a short form of a canonical key: ↵ for enter, ^x for ctrl+x.
func keyLabel(k string) string {
	r := strings.NewReplacer("ctrl+", "^", "alt+", "⌥", "shift+", "⇧")
	switch k {
	case "enter":
		return "↵"
	case "space":
		return "␣"
	}
	return r.Replace(k)
}

const seqTimeout = config.SequenceTimeout * time.Millisecond
