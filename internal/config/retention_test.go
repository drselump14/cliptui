package config

import (
	"testing"
	"time"
)

func TestParseKeep(t *testing.T) {
	day := 24 * time.Hour
	for in, want := range map[string]Keep{
		"24 hours": {true, 24 * time.Hour},
		"24h":      {true, 24 * time.Hour},
		"7 days":   {true, 7 * day},
		"1 day":    {true, day},
		"2w":       {true, 14 * day},
		"3 Months": {true, 90 * day},
		"3mo":      {true, 90 * day},
		"1 year":   {true, 365 * day},
		"forever":  {true, 0},
		"":         {true, 0},
		"off":      {false, 0},
		"never":    {false, 0},
	} {
		got, err := ParseKeep(in)
		if err != nil || got != want {
			t.Errorf("ParseKeep(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, bad := range []string{"3m", "3", "-1 days", "0 days", "soon", "7 fortnights"} {
		if _, err := ParseKeep(bad); err == nil {
			t.Errorf("ParseKeep(%q): want an error", bad)
		}
	}
}

func TestRetentionDefaults(t *testing.T) {
	r, err := Config{}.Retention()
	if err != nil {
		t.Fatal(err)
	}
	if r.Text.For != 90*24*time.Hour || r.Images.For != 7*24*time.Hour || r.Max != 0 {
		t.Fatalf("defaults: %+v", r)
	}
	if _, err := (Config{KeepImages: "7 fortnights"}).Retention(); err == nil {
		t.Fatal("bad keep_images: want an error")
	}
}
