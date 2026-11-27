//go:build windows

package main

import (
	"testing"
	"unsafe"
)

func TestMibIfRow2ABI(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("64-bit Windows ABI offset test")
	}
	var row mibIfRow2
	if got := unsafe.Sizeof(row); got != 1352 {
		t.Fatalf("MIB_IF_ROW2 size = %d, want 1352", got)
	}
	if got := unsafe.Offsetof(row.Type); got != 1128 {
		t.Fatalf("Type offset = %d, want 1128", got)
	}
	if got := unsafe.Offsetof(row.OperStatus); got != 1156 {
		t.Fatalf("OperStatus offset = %d, want 1156", got)
	}
	if got := unsafe.Offsetof(row.InOctets); got != 1208 {
		t.Fatalf("InOctets offset = %d, want 1208", got)
	}
	if got := unsafe.Offsetof(row.OutOctets); got != 1280 {
		t.Fatalf("OutOctets offset = %d, want 1280", got)
	}
	var tbl mibIfTable2
	if got := unsafe.Offsetof(tbl.Table); got != 8 {
		t.Fatalf("MIB_IF_TABLE2 Table offset = %d, want 8", got)
	}
}
