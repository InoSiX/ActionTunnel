package main

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhoneBackupRead093(t *testing.T) {
	d := t.TempDir()
	w := func(p, s string) {
		f := filepath.Join(d, "bk", filepath.FromSlash(p))
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("Contacts/Contacts 2026-12-01 1000.vcf", "BEGIN:VCARD\r\nVERSION:2.1\r\nN:Smith;Ann;;;\r\nFN:Ann Smith\r\nTEL;CELL:+1 (555) 123-4567\r\nEND:VCARD\r\nBEGIN:VCARD\r\nFN;CHARSET=UTF-8;ENCODING=QUOTED-PRINTABLE:Bob=20Z\r\nTEL;HOME:555-0000\r\nEND:VCARD\r\n")
	w("Contacts/Contacts 2026-11-01 1000.vcf", "BEGIN:VCARD\r\nFN:Old\r\nEND:VCARD\r\n")
	w("Messages/Messages 2026-12-01 1000.xml", `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<smses count="3">
  <sms address="5551234567" date="1700000000000" type="1" body="hi there" contact_name="(Unknown)" />
  <sms address="+15551234567" date="1700000100000" type="2" body="hello&#10;back" contact_name="(Unknown)" />
  <mms date="1700000200000" msg_box="1" address="5550000" contact_name="(Unknown)">
    <parts>
      <part seq="0" ct="application/smil" text="null" />
      <part seq="1" ct="image/jpeg" text="null" data="AAAA" />
    </parts>
    <addrs><addr address="5550000" type="137" charset="106" /></addrs>
  </mms>
</smses>`)
	w("Call log/Call log 2026-12-01 1000.xml", `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<calls count="2">
  <call number="5551234567" duration="60" date="1700000000000" type="1" contact_name="(Unknown)" />
  <call number="5559999" duration="0" date="1700000500000" type="3" contact_name="Joe" />
</calls>`)
	w("Apps/App list 2026-12-01 1000.json", `{"apps":[{"name":"Zed","package":"z.z"},{"name":"Alpha","package":"a.a"}]}`)
	w("Apps/Alpha (a.a)/1.0/base.apk", "apk")
	w("2026/12/IMG_1.jpg", "jpg")
	w("2026/12/VID_1.mp4", "mp4!")
	w("Music/song.mp3", "mp3")
	w("Documents/Download/book.pdf", "pdf")
	w("Phone info.json", `{"name":"Galaxy"}`)
	st := &localStore{base: d}
	sc, err := pbWalk(st, "bk", true, "t")
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.files["photos"]) != 1 || len(sc.files["videos"]) != 1 || len(sc.files["music"]) != 1 || len(sc.files["docs"]) != 1 || len(sc.files["apps"]) != 1 {
		t.Fatalf("files %+v", sc.files)
	}
	if len(sc.snaps["contacts"]) != 2 || sc.snaps["contacts"][0].Name != "Contacts 2026-12-01 1000.vcf" || len(sc.snaps["sms"]) != 1 || len(sc.snaps["calls"]) != 1 || len(sc.snaps["apps"]) != 1 {
		t.Fatalf("snaps %+v", sc.snaps)
	}
	for k, want := range map[string]int{"contacts": 2, "sms": 3, "calls": 2, "apps": 2} {
		if n, err := pbCount(st, filepath.ToSlash(filepath.Join("bk", sc.snaps[k][0].Path)), k); err != nil || n != want {
			t.Fatalf("%s count %d %v", k, n, err)
		}
	}
	c, _ := pbContacts(st, "bk/"+sc.snaps["contacts"][0].Path)
	if len(c) != 2 || c[0]["name"] != "Ann Smith" || c[1]["name"] != "Bob Z" {
		t.Fatalf("contacts %v", c)
	}
	names := pbNames(st, "bk", sc)
	conv, err := pbMessages(st, "t", "bk", sc.snaps["sms"], "", names)
	if err != nil || len(conv) != 2 || conv[1]["name"] != "Ann Smith" || conv[1]["count"] != 2 || conv[0]["last"] != "[image]" {
		t.Fatalf("conv %v %v", conv, err)
	}
	msgs, _ := pbMessages(st, "t", "bk", sc.snaps["sms"], "5551234567", names)
	if len(msgs) != 2 || msgs[1]["out"] != true {
		t.Fatalf("msgs %v", msgs)
	}
	calls, _ := pbCalls(st, "t", "bk", sc.snaps["calls"], names)
	if len(calls) != 2 || calls[0]["type"] != "missed" || calls[1]["name"] != "Ann Smith" {
		t.Fatalf("calls %v", calls)
	}
	apps, _ := pbApps(st, "bk/"+sc.snaps["apps"][0].Path, sc)
	if len(apps) != 2 || apps[0]["name"] != "Alpha" || apps[0]["apkBytes"].(int64) != 3 {
		t.Fatalf("apps %v", apps)
	}
}

// The inline pictures are left out as the file is read, also when the marker falls across two reads.
func TestPhoneBackupNoData(t *testing.T) {
	in := `<smses><sms body="say data=&quot;x" /><part data="` + strings.Repeat("A", 300) + `" /><part data="" x="1"/></smses>`
	want := `<smses><sms body="say data=&quot;x" /><part data="" /><part data="" x="1"/></smses>`
	for size := 16; size < 80; size++ {
		got, err := io.ReadAll(&pbNoData{r: bufio.NewReaderSize(strings.NewReader(in), size)})
		if err != nil || string(got) != want {
			t.Fatalf("size %d: %v %q", size, err, got)
		}
	}
}

// Each backup adds only what is new: the files read as one list, with nothing twice.
func TestPhoneBackupFilesTogether(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "bk", "Messages"), 0o755)
	w := func(name, body string) {
		if err := os.WriteFile(filepath.Join(d, "bk", "Messages", name), []byte("<smses>"+body+"</smses>"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	one := `<sms address="5551234567" date="1700000000000" type="4" body="one" />`
	two := `<sms address="5551234567" date="1700000100000" type="1" body="two" />`
	w("Messages 2026-12-01 1000.xml", one)
	st := &localStore{base: d}
	read := func(want int) []map[string]any {
		sc, err := pbSnaps(st, "bk")
		if err != nil {
			t.Fatal(err)
		}
		m, err := pbMessages(st, "together", "bk", sc.snaps["sms"], "5551234567", nil)
		if err != nil || len(m) != want {
			t.Fatalf("want %d: %v %v", want, m, err)
		}
		return m
	}
	read(1)
	// a newer file with the same message (now sent) and a new one
	w("Messages 2026-12-01 100000.xml", strings.Replace(one, `type="4"`, `type="2"`, 1)+two)
	if m := read(2); m[0]["body"] != "one" || m[1]["body"] != "two" {
		t.Fatalf("order %v", m)
	}
	// a file removed: read again from what is left
	os.Remove(filepath.Join(d, "bk", "Messages", "Messages 2026-12-01 100000.xml"))
	read(1)
}

func TestPhoneBackupDiskIndex(t *testing.T) {
	d := t.TempDir()
	idxDir := filepath.Join(d, "idx")
	os.MkdirAll(filepath.Join(d, "bk", "Messages"), 0o755)
	msgPath := filepath.Join(d, "bk", "Messages", "Messages 2026-12-01 1000.xml")
	if err := os.WriteFile(msgPath, []byte(`<smses count="1"><sms address="5551234567" date="1700000000000" type="1" body="saved" /></smses>`), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &localStore{base: d}
	sc, err := pbSnaps(st, "bk")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := pbMessagesWithIndex(st, "disk-test", "bk", sc.snaps["sms"], "", nil, idxDir)
	if err != nil || len(conv) != 1 || conv[0]["last"] != "saved" {
		t.Fatalf("first read: %v %v", conv, err)
	}
	// Simulate process restart by dropping the in-memory cache.
	pbMergedMu.Lock()
	delete(pbMergedCache, pbMergedKey("disk-test", "sms"))
	pbMergedMu.Unlock()
	// Verify contact name resolves dynamically on the warm disk index without invalidating it.
	names := map[string]string{numKey("5551234567"): "Alice"}
	conv2, err := pbMessagesWithIndex(st, "disk-test", "bk", sc.snaps["sms"], "", names, idxDir)
	if err != nil || len(conv2) != 1 || conv2[0]["name"] != "Alice" || conv2[0]["last"] != "saved" {
		t.Fatalf("reload with names: %v %v", conv2, err)
	}
	msgs, err := pbMessagesWithIndex(st, "disk-test", "bk", sc.snaps["sms"], "5551234567", names, idxDir)
	if err != nil || len(msgs) != 1 || msgs[0]["date"].(int64) != 1700000000 {
		t.Fatalf("reload msgs: %v %v", msgs, err)
	}
}
