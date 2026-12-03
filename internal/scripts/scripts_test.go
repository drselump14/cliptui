package scripts

import (
	"os/exec"
	"slices"
	"testing"
)

func TestBundledScripts(t *testing.T) {
	names := Names()
	for _, want := range []string{"save-to-1password", "upload-s3"} {
		if !slices.Contains(names, want) {
			t.Errorf("Names() = %v, missing %q", names, want)
		}
	}
	for _, name := range names {
		src, ok := Source(name)
		if !ok {
			t.Fatalf("Source(%q) not found", name)
		}
		if Summary(src) == "" {
			t.Errorf("%s: no summary comment after the shebang", name)
		}
		// sh -n: parse only, catches syntax errors without running anything
		if out, err := exec.Command("sh", "-n", "-c", src).CombinedOutput(); err != nil {
			t.Errorf("%s: sh -n: %v\n%s", name, err, out)
		}
	}
}

func TestSourceRejectsPaths(t *testing.T) {
	for _, name := range []string{"", "../main", "upload-s3.sh", "x/y"} {
		if _, ok := Source(name); ok {
			t.Errorf("Source(%q) ok, want not found", name)
		}
	}
}

func TestSummary(t *testing.T) {
	src := "#!/bin/sh\n#\n# Does a thing.\n# more\necho hi\n"
	if got := Summary(src); got != "Does a thing." {
		t.Errorf("Summary = %q", got)
	}
	if got := Summary("#!/bin/sh\necho hi\n"); got != "" {
		t.Errorf("Summary without comment = %q, want empty", got)
	}
}
