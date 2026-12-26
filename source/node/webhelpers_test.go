package main

import (
	"os"
	"strings"
	"testing"
)

// Every page formats times with when(). Chromium has its own window.when (it returns an
// Observable), so losing the helper shows "[object Observable]" instead of failing loudly.
func TestWebTimeHelperDefined(t *testing.T) {
	b, err := os.ReadFile("web/core.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "\nconst when=t=>") {
		t.Fatal("web/core.js no longer defines the when() time helper")
	}
}
