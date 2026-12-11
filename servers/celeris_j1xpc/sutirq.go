package main

// Job 1 gate lane, round 2 (throwaway branch ab/job1gate-*, not for merge): the interrupt map at the SUT knob's checks. Identical in every
// servers/celeris_j1* module of the lane.
//
//	PROBATORIUM_SUT_IRQMAP  unset or empty: off, nothing is read. "1": at at=start (before celeris starts), at=after-start (5 s after Start)
//	                        and at=shutdown (on the signal, before Shutdown), /proc/interrupts is read and every row whose counts sum
//	                        above 0 is logged. Any other value: only the rows whose description contains that text (a NIC name such as
//	                        enp49s0; the SUT env charset allows letters, digits and -).
//
// Lines (log.Printf, so into server.log), one header and one per row:
//
//	SUTIRQ at=<at> cpus=<n> rows=<logged> of=<rows read> filter=<value>
//	SUTIRQ at=<at> irq=<id> total=<sum> counts=<cpu0,cpu1,...> desc="<the rest of the row>"
//
// The reader takes, per row and CPU, shutdown minus start: the interrupts each CPU serviced while the column ran (one window: the lane puts
// one cell in each interrupt-cell column). A read error logs one SUTIRQ line with error= and nothing else; it never stops the server.

import (
	"bufio"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"strings"
)

const sutIRQEnv = "PROBATORIUM_SUT_IRQMAP"

// sutIRQPath is a variable for the tests.
var sutIRQPath = "/proc/interrupts"

type irqRow struct {
	id     string
	counts []uint64
	total  uint64
	desc   string
}

// parseInterrupts reads /proc/interrupts: a header of CPU names, then rows "<id>: <count per CPU...> <description>". A row with fewer counts
// than CPUs (ERR:, MIS:) keeps the counts it has.
func parseInterrupts(r io.Reader) (ncpu int, rows []irqRow, err error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return 0, nil, err
		}
		return 0, nil, fmt.Errorf("empty")
	}
	for _, f := range strings.Fields(sc.Text()) {
		if strings.HasPrefix(f, "CPU") {
			ncpu++
		}
	}
	if ncpu == 0 {
		return 0, nil, fmt.Errorf("no CPU header in %q", sc.Text())
	}
	for sc.Scan() {
		// The id ends at the first ':'. The kernel does not always put a space after it: on arm64 the IPI rows print
		// "IPI1:%10u", so a 10-digit count on CPU0 is glued to the id ("IPI1:4273118906 3435887240 ..." on msr1).
		id, rest, ok := strings.Cut(sc.Text(), ":")
		id = strings.TrimSpace(id)
		if !ok || id == "" || strings.ContainsAny(id, " \t") {
			continue
		}
		f := append([]string{id + ":"}, strings.Fields(rest)...)
		row := irqRow{id: id}
		i := 1
		for ; i < len(f) && i <= ncpu; i++ {
			v, perr := strconv.ParseUint(f[i], 10, 64)
			if perr != nil {
				break
			}
			row.counts = append(row.counts, v)
			row.total += v
		}
		row.desc = strings.Join(f[i:], " ")
		rows = append(rows, row)
	}
	return ncpu, rows, sc.Err()
}

// sutIRQLines returns the lines to log for one check, given the filter value.
func sutIRQLines(at, filter string, ncpu int, rows []irqRow) []string {
	var out []string
	for _, r := range rows {
		if filter == "1" {
			if r.total == 0 {
				continue
			}
		} else if !strings.Contains(r.desc, filter) {
			continue
		}
		cs := make([]string, len(r.counts))
		for i, c := range r.counts {
			cs[i] = strconv.FormatUint(c, 10)
		}
		out = append(out, fmt.Sprintf("SUTIRQ at=%s irq=%s total=%d counts=%s desc=%q", at, r.id, r.total, strings.Join(cs, ","), r.desc))
	}
	head := fmt.Sprintf("SUTIRQ at=%s cpus=%d rows=%d of=%d filter=%s", at, ncpu, len(out), len(rows), filter)
	return append([]string{head}, out...)
}

// sutIRQLog logs the interrupt map at one check when PROBATORIUM_SUT_IRQMAP is set.
func sutIRQLog(at string) {
	filter := strings.TrimSpace(os.Getenv(sutIRQEnv))
	if filter == "" {
		return
	}
	f, err := os.Open(sutIRQPath)
	if err != nil {
		log.Printf("SUTIRQ at=%s error=%q", at, err.Error())
		return
	}
	defer f.Close()
	ncpu, rows, err := parseInterrupts(f)
	if err != nil {
		log.Printf("SUTIRQ at=%s error=%q", at, err.Error())
		return
	}
	for _, l := range sutIRQLines(at, filter, ncpu, rows) {
		log.Print(l)
	}
}
