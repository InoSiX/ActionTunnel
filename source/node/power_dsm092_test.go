package main

import "testing"

func TestDSMConnFor(t *testing.T) {
	mine := map[string]bool{"192.168.24.101": true, "localhost": true}
	nas := ConnRec{Name: "NAS", Type: "synology", Settings: map[string]string{"url": "https://192.168.24.101:5001"}}
	other := ConnRec{Name: "Other", Type: "synology", Settings: map[string]string{"url": "https://192.168.24.50:5001"}}
	qb := ConnRec{Name: "qb", Type: "qbittorrent", Settings: map[string]string{"url": "http://192.168.24.101:8080"}}
	if r, ok := dsmConnFor([]ConnRec{other, qb, nas}, mine); !ok || r.Name != "NAS" {
		t.Fatalf("want the addon pointing at this NAS, got %v %v", r.Name, ok)
	}
	if r, ok := dsmConnFor([]ConnRec{qb, other}, mine); !ok || r.Name != "Other" {
		t.Fatalf("the only Synology addon should be used, got %v %v", r.Name, ok)
	}
	if _, ok := dsmConnFor([]ConnRec{qb}, mine); ok {
		t.Fatal("no Synology addon must not pick one")
	}
	two := other
	two.Name = "Two"
	if _, ok := dsmConnFor([]ConnRec{other, two}, mine); ok {
		t.Fatal("two Synology addons elsewhere must not guess")
	}
}
