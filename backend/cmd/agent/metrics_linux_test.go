package main

import "testing"

func TestLinuxMetricsAreMeasured(t *testing.T) {
	m := getSystemMetrics()
	if m.RAMUsagePct == nil || *m.RAMUsagePct <= 0 || m.DiskUsagePct == nil {
		t.Fatalf("memory or root disk not measured: %+v", m)
	}
	if m.NetRxKBps != nil {
		t.Fatal("first network sample cannot have a rate")
	}
}
