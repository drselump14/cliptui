package rules

import (
	"strings"
	"testing"
	"time"

	"cliptui/internal/config"
	"cliptui/internal/store"
)

func text(s string) store.Clip { return store.Clip{Kind: store.KindText, Text: s} }

func TestBuiltin(t *testing.T) {
	rs, err := New(nil, true)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		text, want string
	}{
		{"sk-" + strings.Repeat("a1B2", 10), "secret"},
		{"ghp_" + strings.Repeat("x", 36), "secret"},
		{"AKIA" + strings.Repeat("Z", 16), "secret"},
		{"AGE-SECRET-KEY-1" + strings.Repeat("QPZRY9X8GF", 5) + "2TVDW0S3", "secret"},
		{"-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----", "secret"},
		{"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.sig_part", "secret"},
		{"Tr0ub4dor&3xyz", "secret"}, // password-like: all four classes
		{"<div class=\"x\">hi</div>", "html"},
		{"<!DOCTYPE html>\n<html><body>x</body></html>", "html"},
		{"https://example.com/a?b=c", "url"},
		// Not secrets: missing a character class, spaces, or a URL.
		{"0f8fad5b-d9cb-469f-a165-70867728950e", ""},
		{`fmt.Println("hello")`, ""},
		{"Hello World 2024!", ""},
		{"https://Example.com/P4ss!word", "url"},
		{"a < b && c > d", ""},
	}
	for _, c := range cases {
		r, ok := rs.Match(text(c.text))
		got := ""
		if ok {
			got = r.Name
		}
		if got != c.want {
			t.Errorf("Match(%q) = %q, want %q", c.text, got, c.want)
		}
	}
	if _, ok := rs.Match(store.Clip{Kind: store.KindImage, ImagePath: "/x.png"}); ok {
		t.Error("an image matched a text-only built-in rule")
	}
}

func TestUserRulesFirstAndBadRegexp(t *testing.T) {
	rs, err := New([]config.Rule{
		{Name: "bad", Match: "("},
		{Name: "otp", Match: `^\d{6}$`, Mask: true},
		{Name: "ocr", Kind: "image", PreviewCmd: "echo {{file}}"},
		{Name: "mine", Match: `^https://example\.com`},
	}, true)
	if err == nil || !strings.Contains(err.Error(), "bad") {
		t.Fatalf("want an error naming the bad rule, got %v", err)
	}
	if r, _ := rs.Match(text("123456")); r.Name != "otp" || !r.Mask {
		t.Errorf("otp: got %+v", r)
	}
	if r, _ := rs.Match(text("https://example.com/x")); r.Name != "mine" {
		t.Errorf("user rule should beat built-in url, got %q", r.Name)
	}
	img := store.Clip{Kind: store.KindImage, ImagePath: "/tmp/it's.png"}
	r, ok := rs.Match(img)
	if !ok || r.Name != "ocr" {
		t.Fatalf("image rule: got %+v", r)
	}
	out, err := RunPreview(r, img, 5*time.Second)
	if err != nil || strings.TrimSpace(string(out)) != "/tmp/it's.png" {
		t.Errorf("RunPreview = %q, %v", out, err)
	}

	// A user rule named "secret" doesn't inherit the password heuristic.
	rs, _ = New([]config.Rule{{Name: "secret", Match: `^nope$`, Mask: true}}, false)
	if _, ok := rs.Match(text("Tr0ub4dor&3xyz")); ok {
		t.Error("user secret rule matched a password-like string")
	}
}

func TestPreviewTimeout(t *testing.T) {
	r := config.Rule{Name: "slow", PreviewCmd: "sleep 5 | cat"}
	start := time.Now()
	if _, err := RunPreview(r, text("x"), 200*time.Millisecond); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Errorf("want timeout, got %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Error("timeout didn't cut the command off")
	}
}

// A user rule named after a built-in, with no match of its own, takes the
// built-in's pattern (but not its password guess) and keeps its own extras.
func TestUserRuleInheritsBuiltin(t *testing.T) {
	s, err := New([]config.Rule{{Name: "secret", OnCopy: "save"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	key := store.Clip{Kind: store.KindText, Text: "sk-" + strings.Repeat("a1B2", 8)}
	r, ok := s.Match(key)
	if !ok || r.OnCopy != "save" || !r.Mask {
		t.Errorf("API key: got %+v, %v; want the user's secret rule, masked, with on_copy", r, ok)
	}
	pw := store.Clip{Kind: store.KindText, Text: "Tr0ub4dor&3xyz"}
	r, ok = s.Match(pw)
	if !ok || r.Name != "secret" || r.OnCopy != "" {
		t.Errorf("password-like: got %+v, %v; want the built-in secret rule (no on_copy)", r, ok)
	}
	plain := store.Clip{Kind: store.KindText, Text: "hello world"}
	if r, ok := s.Match(plain); ok {
		t.Errorf("plain text matched %+v", r)
	}
}
