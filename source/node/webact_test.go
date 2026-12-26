package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Every data-act name shares one table (ACT), so a second file giving a name a new action
// silently takes over the first file's buttons (the addon bar's "scOpen" in 1.0.11).
func TestWebActionNamesAreUsedOnce(t *testing.T) {
	files, err := filepath.Glob("web/*.js")
	if err != nil || len(files) == 0 {
		t.Fatal("no web scripts", err)
	}
	re := regexp.MustCompile(`(?m)(?:^|;)[ \t]*ACT\.(\w+)[ \t]*=[^=]`)
	seen := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if first, ok := seen[m[1]]; ok {
				t.Errorf("ACT.%s is set in %s and again in %s", m[1], first, f)
			}
			seen[m[1]] = f
		}
	}
}
