package main

import (
	"os"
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

// TestParseInterruptsMsr1Capture feeds a REAL msr1 capture through the hook's parser and line builder.
// Fixture testdata/msr1_interrupts_run47973929731.txt: the 66 rows of the bench's own cell.end.txt capture (ansible/tasks/run_bench_cell.yml,
// `grep -E "enp|IPI0|IPI1" /proc/interrupts` on msr1, column 00-pjc-01-main of probatorium run 47973929731, JOB2CAUSE, file sha256
// 9a3908caac79939def24ca0c2cabcf75df766f716d3fc1ea62fa06813c644c54): the 32 enp49s0 and 32 enp1s0 NIC queue rows and the IPI0 and IPI1
// summary rows, verbatim. Added by the builder because the capture's grep drops them: the CPU0..CPU11 header line (msr1 has 12 CPUs) and a
// last "Err:          0" row in the arm64 kernel's format (no msr1 Err row exists in any capture).
func TestParseInterruptsMsr1Capture(t *testing.T) {
	f, err := os.Open("testdata/msr1_interrupts_run47973929731.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ncpu, rows, err := parseInterrupts(f)
	if err != nil || ncpu != 12 || len(rows) != 67 {
		t.Fatalf("ncpu %d rows %d err %v, want 12 67 nil", ncpu, len(rows), err)
	}
	nic := map[string]int{}
	for _, r := range rows {
		switch {
		case strings.HasPrefix(lastField(r.desc), "enp49s0-"):
			nic["enp49s0"]++
		case strings.HasPrefix(lastField(r.desc), "enp1s0-"):
			nic["enp1s0"]++
		}
		if strings.Contains(r.desc, "enp") && (len(r.counts) != 12 || !strings.HasPrefix(r.desc, "ITS-PCI-MSIX-")) {
			t.Fatalf("NIC row %s: %d counts, desc %q", r.id, len(r.counts), r.desc)
		}
	}
	if nic["enp49s0"] != 32 || nic["enp1s0"] != 32 {
		t.Fatalf("NIC rows %v, want 32 and 32", nic)
	}
	byID := map[string]irqRow{}
	for _, r := range rows {
		byID[r.id] = r
	}
	// a NIC row whose interrupts all land on one CPU: enp49s0-0 (IRQ 127) on CPU 6, enp49s0-8 (IRQ 135) on CPU 8
	if r := byID["127"]; r.total != 2232353715 || r.counts[6] != 2232353715 || r.desc != "ITS-PCI-MSIX-0000:31:00.0 0 Edge enp49s0-0" {
		t.Fatalf("IRQ 127: %+v", r)
	}
	if r := byID["135"]; r.counts[8] != 2665957304 || r.total != 2665957304 {
		t.Fatalf("IRQ 135: %+v", r)
	}
	// the summary rows: IPI1's CPU0 count is glued to its id ("IPI1:4273118906"); both keep 12 counts and their text
	if r := byID["IPI1"]; len(r.counts) != 12 || r.counts[0] != 4273118906 || r.counts[11] != 2916259499 || r.desc != "Function call interrupts" {
		t.Fatalf("IPI1: %+v", r)
	}
	if r := byID["IPI0"]; len(r.counts) != 12 || r.counts[0] != 60236585 || r.desc != "Rescheduling interrupts" {
		t.Fatalf("IPI0: %+v", r)
	}
	if r := byID["Err"]; len(r.counts) != 1 || r.total != 0 || r.desc != "" {
		t.Fatalf("Err: %+v", r)
	}
	// filter "1": the rows that fired: 6 NIC rows and the two IPI rows (Err is 0)
	all := sutIRQLines("shutdown", "1", ncpu, rows)
	if len(all) != 9 || all[0] != "SUTIRQ at=shutdown cpus=12 rows=8 of=67 filter=1" {
		t.Fatalf("filter 1: %q", all)
	}
	// a NIC-name filter: exactly the 32 enp49s0 rows, each with 12 counts
	n := sutIRQLines("start", "enp49s0", ncpu, rows)
	if len(n) != 33 || n[1] != `SUTIRQ at=start irq=127 total=2232353715 counts=0,0,0,0,0,0,2232353715,0,0,0,0,0 desc="ITS-PCI-MSIX-0000:31:00.0 0 Edge enp49s0-0"` {
		t.Fatalf("filter enp49s0: %d lines, first %q", len(n), n[1])
	}
	for _, l := range n[1:] {
		if strings.Count(strings.SplitN(strings.SplitN(l, "counts=", 2)[1], " ", 2)[0], ",") != 11 {
			t.Fatalf("not 12 counts: %s", l)
		}
	}
	for _, l := range all {
		t.Log(l)
	}
}

func lastField(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return f[len(f)-1]
}
