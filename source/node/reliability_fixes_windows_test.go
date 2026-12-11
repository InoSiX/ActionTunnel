//go:build windows

package main

import (
	"testing"
	"unsafe"
)

func TestMibIfRow2Layout(t *testing.T) {
	var row mibIfRow2
	if got := unsafe.Sizeof(row); got != 1352 {
		t.Fatalf("sizeof(mibIfRow2) = %d, want 1352", got)
	}
	if got := unsafe.Offsetof(row.PhysicalAddressLength); got != 1056 {
		t.Fatalf("offsetof(PhysicalAddressLength) = %d, want 1056", got)
	}
	if got := unsafe.Offsetof(row.Type); got != 1128 {
		t.Fatalf("offsetof(Type) = %d, want 1128", got)
	}
	if got := unsafe.Offsetof(row.OperStatus); got != 1156 {
		t.Fatalf("offsetof(OperStatus) = %d, want 1156", got)
	}
	if got := unsafe.Offsetof(row.TransmitLinkSpeed); got != 1192 {
		t.Fatalf("offsetof(TransmitLinkSpeed) = %d, want 1192", got)
	}
	if got := unsafe.Offsetof(row.InOctets); got != 1208 {
		t.Fatalf("offsetof(InOctets) = %d, want 1208", got)
	}
	if got := unsafe.Offsetof(row.OutOctets); got != 1280 {
		t.Fatalf("offsetof(OutOctets) = %d, want 1280", got)
	}
	var tbl mibIfTable2
	if got := unsafe.Offsetof(tbl.Table); got != 8 {
		t.Fatalf("offsetof(mibIfTable2.Table) = %d, want 8", got)
	}
}
