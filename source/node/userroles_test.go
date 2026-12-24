package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRolesKeepOldAccounts(t *testing.T) {
	old := &UserRec{Name: "vic", Status: "active", Role: "viewer", Perms: map[string][]string{"files.read": {"*"}}}
	for p := range openBefore {
		if !old.can(p, "*") {
			t.Errorf("an account from before roles lost %s", p)
		}
	}
	if old.backupAll() {
		t.Error("an old viewer must not see everyone's backups")
	}
	perms, err := cleanPerms(map[string][]string{}, "viewer", true, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := &UserRec{Name: "val", Status: "active", Role: "viewer", Perms: perms}
	if !v.can("files.read", "A") || v.can("chat.use", "*") || v.can("backups.own", "*") || v.can("files.write", "A") {
		t.Errorf("viewer baseline is wrong: %v", perms)
	}
	if _, err := cleanPerms(nil, "admin", true, false, nil); err == nil {
		t.Error("only the master may grant what an admin has")
	}
}

func TestOthersBackups(t *testing.T) {
	a := &App{}
	a.db.Recs = map[string]*Record{}
	put := func(u UserRec) *UserRec {
		d, _ := json.Marshal(u)
		a.db.Recs[rkey("user", u.Name)] = &Record{Kind: "user", ID: u.Name, Data: d}
		return &u
	}
	mine := func(role string) map[string][]string {
		p, _ := cleanPerms(map[string][]string{roPerm: {"A:Media"}}, role, true, true, nil)
		return p
	}
	ann := put(UserRec{Name: "ann", Status: "active", Role: "member", Perms: mine("member"), Folders: []string{"*"},
		PhoneBackups: []PhoneBackupRef{{Dst: "n/A/Phones/Ann"}}})
	bob := put(UserRec{Name: "bob", Status: "active", Role: "power", Perms: mine("power"), Folders: []string{"*"}})
	adm := put(UserRec{Name: "adm", Status: "active", Role: "admin", Perms: mine("admin")})
	loc := func(s string) Loc { l, _ := parseLoc(s); return l }
	for _, c := range []struct {
		u            *UserRec
		path         string
		covers, want bool
	}{
		{ann, "n/A/Phones/Ann/contacts", false, false},
		{bob, "n/A/Phones/Ann/contacts", false, true},
		{bob, "n/A/Phones/ann", false, true}, // Windows paths ignore case
		{bob, "n/A/Phones", false, false},    // the folder above may be browsed
		{bob, "n/A/Phones", true, true},      // but not copied or deleted whole
		{bob, "n/A/Phones/Annex", false, false},
		{adm, "n/A/Phones/Ann", true, false},
	} {
		if got := a.othersBackupLocked(c.u, loc(c.path), c.covers); got != c.want {
			t.Errorf("%s %s covers=%v: %v", c.u.Name, c.path, c.covers, got)
		}
	}
	if a.fsAuthL(&Ctx{Name: "ann", U: ann}, loc("n/A/Media/x"), true) == nil {
		t.Error("a view-only folder was writable")
	}
	if err := a.fsAuthL(&Ctx{Name: "ann", U: ann}, loc("n/A/Media/x"), false); err != nil {
		t.Error(err)
	}
}

func TestPCBackupFolders(t *testing.T) {
	a := &App{}
	a.db.Recs = map[string]*Record{}
	put := func(kind, id string, v any) {
		d, _ := json.Marshal(v)
		a.db.Recs[rkey(kind, id)] = &Record{Kind: kind, ID: id, Data: d}
	}
	member := func(name string, backups ...string) *UserRec {
		p, _ := cleanPerms(nil, "member", true, true, nil)
		u := &UserRec{Name: name, Status: "active", Role: "member", Perms: p, PCBackups: backups}
		put("user", name, u)
		return u
	}
	// no saved job: the folder stays private after the job is deleted
	ann, bob := member("ann", "n/A/Media/Saves/ROG"), member("bob")
	loc := func(s string) Loc { l, _ := parseLoc(s); return l }
	for _, c := range []struct {
		u            *UserRec
		path         string
		covers, want bool
	}{
		{ann, "n/A/Media/Saves/ROG/x", false, false},
		{bob, "n/A/Media/Saves/rog/x", false, true},
		{bob, "n/A/Media/Saves", false, false},
		{bob, "n/A/Media/Saves", true, true},
		{bob, "n/A/Media/Saves/Other", true, false},
	} {
		if got := a.othersBackupLocked(c.u, loc(c.path), c.covers); got != c.want {
			t.Errorf("%s %s covers=%v: %v", c.u.Name, c.path, c.covers, got)
		}
	}
	ents := []Entry{{Name: "ROG", Dir: true}, {Name: "Other", Dir: true}}
	got := a.hideOthersBackups(&Ctx{Name: "bob", U: bob}, loc("n/A/Media/Saves"), ents)
	if len(got) != 1 || got[0].Name != "Other" || ents[0].Name != "ROG" {
		t.Errorf("listing: %+v", got)
	}
	if !a.hiddenBackupsLocked(bob)("A", "Media/Saves/ROG/x.txt") {
		t.Error("search showed another account's backup")
	}
}

func TestPCBackupsLeftOutOfFiles(t *testing.T) {
	a := &App{}
	a.db.Recs = map[string]*Record{}
	d, _ := json.Marshal(&UserRec{Name: "ann", Status: "active", PCBackups: []string{"n/A/Media/Saves/ROG"}})
	a.db.Recs[rkey("user", "ann")] = &Record{Kind: "user", ID: "ann", Data: d}
	// a job from before the save folder layout: its copies sit under a shared destination
	d, _ = json.Marshal(&SavedJobRec{JobSpec: JobSpec{Name: "Backup: PC", Src: []string{"n/B/Games", "n/B/Backup · Docs"}, Dst: "n/A/Media/Old"}, Owner: "ann"})
	a.db.Recs[rkey("savedjob", "s1")] = &Record{Kind: "savedjob", ID: "s1", Data: d}
	got := []string{}
	for _, x := range a.pcDestsLocked() {
		got = append(got, x.dest)
	}
	want := []string{"n/A/Media/Old/Backup · Docs", "n/A/Media/Old/Games", "n/A/Media/Saves/ROG"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("destinations: %v", got)
	}
	l, _ := parseLoc("n/A/Media/Saves")
	ents := []Entry{{Name: "ROG", Dir: true}, {Name: "Films", Dir: true}}
	files := a.filesListing(httptest.NewRequest("GET", "/api/fs/list?files=1", nil), l, ents)
	if len(files) != 1 || files[0].Name != "Films" || ents[0].Name != "ROG" {
		t.Errorf("Files listing: %+v", files)
	}
	if all := a.filesListing(httptest.NewRequest("GET", "/api/fs/list", nil), l, ents); len(all) != 2 {
		t.Errorf("a copy or the Backups page lost a folder: %+v", all)
	}
}
