package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestLocalMounts(t *testing.T) {
	const info = `22 1 8:2 / / rw,relatime shared:1 - ext4 /dev/sda2 rw
23 22 0:21 / /proc rw - proc proc rw
24 22 8:1 / /boot rw shared:2 - ext4 /dev/sda1 rw
25 22 8:17 / /srv/my\040data rw - xfs /dev/sdb1 rw
26 22 8:2 /var /mnt/bind ro - ext4 /dev/sda2 rw
27 22 7:0 / /snap/core ro - squashfs /dev/loop0 ro
28 22 0:50 / /mnt/nas rw - nfs4 nas:/export rw
29 22 8:33 / /home rw - ext4 /dev/sdc1 rw
30 29 0:60 / /home ro - tmpfs tmpfs ro
31 22 11:0 / /media/cd ro - udf /dev/sr0 ro
32 22 0:70 / /tank rw - zfs tank rw,xattr
malformed line`
	if got, want := localMounts(strings.NewReader(info)), []string{"/", "/boot", "/tank", "/srv/my data"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("mounts=%q want %q", got, want)
	}
}

func TestUnmeasuredValuesAreNull(t *testing.T) {
	data, err := json.Marshal(AgentReportPayload{systemMetrics: systemMetrics{CPUUsagePct: measuredPct(0)}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"cpu_usage_pct":0`, `"ram_usage_pct":null`, `"temp_celsius":null`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("%s missing in %s", want, data)
		}
	}
	if counterRate(5, 10, 1) != nil || counterRate(10, 5, 0) != nil || *counterRate(4096, 2048, 2) != 1 {
		t.Error("counter rate")
	}
	if parseMilliCelsius([]byte("0\n")) != nil || parseMilliCelsius([]byte("x")) != nil || *parseMilliCelsius([]byte("42500\n")) != 42.5 {
		t.Error("temperature")
	}
	if *measuredPct(140) != 100 || *measuredPct(-1) != 0 {
		t.Error("percent bounds")
	}
}
