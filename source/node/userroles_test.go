package main

import (
	"encoding/json"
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
