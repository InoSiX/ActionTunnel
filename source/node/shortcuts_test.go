package main

import "testing"

func TestShortcutClean(t *testing.T) {
	s := Shortcut{Name: "  Work\n screen ", Node: "a", Mon: 99, Q: "x", FPS: 500, Codec: "zz", Fit: "y"}
	if why := s.clean(); why != "" {
		t.Fatal(why)
	}
	if s.Name != "Work screen" || s.Mon != 0 || s.Q != "m" || s.FPS != 0 || s.Codec != "" || s.Fit != "" {
		t.Fatalf("not tidied: %+v", s)
	}
	for _, bad := range []Shortcut{{Node: "a"}, {Name: "x"}} {
		if bad.clean() == "" {
			t.Fatalf("accepted %+v", bad)
		}
	}
}
