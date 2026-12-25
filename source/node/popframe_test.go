package main

import (
	"os"
	"strings"
	"testing"
)

// A pop-out that keeps the Windows frame shows a second title bar above its own. popApply must ask
// for the borderless window before anything that depends on the kind of pop-out.
func TestEveryPopOutIsBorderless(t *testing.T) {
	b, err := os.ReadFile("web/views-pop.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `function popFrameless(){if(!popPixel())return;popSend("frame",0);`) {
		t.Fatal("popFrameless must send frame:0 for every pop-out in the Windows app, with no test of its kind")
	}
	if !strings.Contains(s, "function popApply(){if(!WV)return;popFrameless();") {
		t.Fatal("popApply must call popFrameless first, before any return for one kind of pop-out")
	}
}
