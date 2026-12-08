package main

import (
	"strings"
	"testing"
)

const irqFixture = `           CPU0       CPU1       CPU2
 11:       1200          0         30     GICv3  27 Level     arch_timer
 98:          0          0          0   ITS-MSI 524288 Edge      enp49s0-0
 99:          5        700          0   ITS-MSI 524289 Edge      enp49s0-1
IPI0:        10         20         30       Rescheduling interrupts
ERR:          0
`

func TestParseInterrupts(t *testing.T) {
	ncpu, rows, err := parseInterrupts(strings.NewReader(irqFixture))
	if err != nil || ncpu != 3 || len(rows) != 5 {
		t.Fatalf("ncpu %d rows %d err %v", ncpu, len(rows), err)
	}
	r := rows[2]
	if r.id != "99" || r.total != 705 || len(r.counts) != 3 || r.counts[1] != 700 || r.desc != "ITS-MSI 524289 Edge enp49s0-1" {
		t.Fatalf("row 99: %+v", r)
	}
	if rows[4].id != "ERR" || len(rows[4].counts) != 1 || rows[4].desc != "" {
		t.Fatalf("ERR row: %+v", rows[4])
	}
	all := sutIRQLines("start", "1", ncpu, rows)
	if len(all) != 4 || !strings.HasPrefix(all[0], "SUTIRQ at=start cpus=3 rows=3 of=5 filter=1") {
		t.Fatalf("filter 1: %q", all)
	}
	nic := sutIRQLines("shutdown", "enp49s0", ncpu, rows)
	if len(nic) != 3 || nic[2] != `SUTIRQ at=shutdown irq=99 total=705 counts=5,700,0 desc="ITS-MSI 524289 Edge enp49s0-1"` {
		t.Fatalf("filter enp49s0: %q", nic)
	}
	if _, _, err := parseInterrupts(strings.NewReader("garbage\n")); err == nil {
		t.Fatal("no CPU header: accepted")
	}
}
