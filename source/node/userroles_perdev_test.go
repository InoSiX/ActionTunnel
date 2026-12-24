package main

import (
	"reflect"
	"testing"
)

func TestRolePermsNarrowedPerDevice(t *testing.T) {
	out, err := cleanPerms(map[string][]string{"power.wake": {"n1", "n2"}, "chat.use": {"n1"}}, "member", true, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out["power.wake"], []string{"n1", "n2"}) {
		t.Fatalf("wake = %v", out["power.wake"])
	}
	if !reflect.DeepEqual(out["chat.use"], []string{"*"}) || !reflect.DeepEqual(out["files.read"], []string{"*"}) {
		t.Fatalf("role baseline lost: %v", out)
	}
	u := &UserRec{Status: "active", Perms: out}
	if !u.can("power.wake", "n1") || u.can("power.wake", "n3") {
		t.Fatal("wake must follow the chosen devices")
	}
}
