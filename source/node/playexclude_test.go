package main

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func TestPlayExclude(t *testing.T) {
	var s SiteSettings
	exes := playExcludeExes(s.playExclude())
	for _, want := range []string{"discord", "ms-teams", "zoom", "ts3client_win64"} {
		if !slices.Contains(exes, want) {
			t.Errorf("the built-in list does not leave out %s", want)
		}
	}
	got := cleanPlayExclude([]string{` "C:\Games\Foo.EXE" `, "foo", "", "Discord"})
	if want := []string{"Foo", "Discord"}; !reflect.DeepEqual(got, want) {
		t.Errorf("cleaned: %q, want %q", got, want)
	}
	// an emptied list stays empty, and is not the built-in one again
	empty := cleanPlayExclude(nil)
	b, _ := json.Marshal(SiteSettings{PlayExclude: &empty})
	var back SiteSettings
	if err := json.Unmarshal(b, &back); err != nil || len(back.playExclude()) != 0 {
		t.Errorf("an empty list came back as %q", back.playExclude())
	}
}
