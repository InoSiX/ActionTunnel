package main

import "testing"

func TestSearchFileIndexes(t *testing.T) {
	a := newTestApp(t)
	a.indexes = map[string]*FolderIndex{}
	putTestRec(t, a, "node", "n1", NodeRec{Name: "PC", Folders: []string{"Movies", "Private"}})
	putTestRec(t, a, "node", "n2", NodeRec{Name: "NAS", Folders: []string{"Media"}})
	a.indexes["n1"] = &FolderIndex{Node: "n1", Entries: []IndexEntry{
		{P: "Movies/Holiday 2024", D: true}, {P: "Movies/Holiday 2024/beach.mkv", S: 5},
		{P: "Movies/my holiday.mp4"}, {P: "Private/holiday secrets.txt"}}}
	a.indexes["n2"] = &FolderIndex{Node: "n2", Entries: []IndexEntry{{P: "Media/Holiday.mkv"}, {P: "Media/other.mkv"}}}
	u := &UserRec{Name: "bob", Status: "active", Perms: map[string][]string{"files.read": {"*"}}, Folders: []string{"n1:Movies", "*:Media"}}
	hits := a.searchFileIndexes(&Ctx{U: u}, "holiday", 10)
	if len(hits) != 3 {
		t.Fatalf("want 3 hits, got %+v", hits)
	}
	if hits[0].Name != "Holiday.mkv" || hits[0].Device != "NAS" || hits[0].Path != "/Holiday.mkv" {
		t.Fatalf("best hit wrong: %+v", hits[0])
	}
	for _, h := range hits {
		if h.Folder == "Private" {
			t.Fatal("a folder the account may not open was searched")
		}
	}
	if h := a.searchFileIndexes(&Ctx{U: u}, "beach mkv", 10); len(h) != 1 || h[0].Path != "/Holiday 2024/beach.mkv" {
		t.Fatalf("two words: %+v", h)
	}
	u.Perms = map[string][]string{"files.read": {"n2"}}
	if h := a.searchFileIndexes(&Ctx{U: u}, "holiday", 10); len(h) != 1 || h[0].Node != "n2" {
		t.Fatalf("device permission ignored: %+v", h)
	}
	// many hits: the best are kept
	big := &FolderIndex{Node: "n2"}
	for i := 0; i < 2000; i++ {
		big.Entries = append(big.Entries, IndexEntry{P: "Media/x/some long holiday name " + string(rune('a'+i%26))})
	}
	big.Entries = append(big.Entries, IndexEntry{P: "Media/zz/holiday"})
	a.indexes["n2"] = big
	if h := a.searchFileIndexes(&Ctx{U: u}, "holiday", 4); len(h) != 4 || h[0].Path != "/zz/holiday" {
		t.Fatalf("best hit lost among many: %+v", h[:1])
	}
}
