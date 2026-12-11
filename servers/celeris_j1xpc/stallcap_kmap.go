package main

// Kernel names are worked out here, on the bench host. NO KERNEL ADDRESS LEAVES THE HOST: the artifacts of this repository are public.
// The folded text holds names only; a kernel frame that cannot be named is written as scKernelUnnamed and counted, never as a number.
// The kernel map (/proc/kallsyms, or /boot/System.map-<release> when kallsyms reads all zeros) is read where it lies and never copied.

import (
	"bufio"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	scKernelUnnamed = "[kernel-unnamed]"
	scUserUnnamed   = "[user-unnamed]"
	scRedacted      = "[kaddr-removed.]" // 16 bytes, as long as what it replaces
)

var scHexRunRe = regexp.MustCompile(`[0-9A-Fa-f]+`)

// scLooksKernel: a run of exactly 16 hex digits that starts with ffff, which is how a kernel address prints. A longer run (a sha256)
// is not one.
func scLooksKernel(run string) bool {
	return len(run) == 16 && strings.EqualFold(run[:4], "ffff")
}

// scRedact removes every such run from a line before it is written anywhere. Nothing should reach it; it is the second net.
func scRedact(s string) string {
	return scHexRunRe.ReplaceAllStringFunc(s, func(run string) string {
		if scLooksKernel(run) {
			return scRedacted
		}
		return run
	})
}

type scSym struct {
	addr uint64
	name string
}

type scKMap struct {
	syms   []scSym
	offset uint64 // how far above its link addresses the kernel runs; never printed
	source string
}

// scLoadSymbols reads the kallsyms or System.map layout, "<address> <type> <name> [module]"; code symbols with a non-zero address.
func scLoadSymbols(r io.Reader, source string) *scKMap {
	m := &scKMap{source: source}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 3 || !strings.ContainsAny(f[1], "tTwW") {
			continue
		}
		a, err := strconv.ParseUint(f[0], 16, 64)
		if err != nil || a == 0 {
			continue
		}
		m.syms = append(m.syms, scSym{a, f[2]})
	}
	if len(m.syms) == 0 {
		return nil
	}
	slices.SortStableFunc(m.syms, func(a, b scSym) int {
		switch {
		case a.addr < b.addr:
			return -1
		case a.addr > b.addr:
			return 1
		}
		return 0
	})
	return m
}

func (m *scKMap) lookup(ip uint64) (string, bool) {
	x := ip - m.offset
	i, found := slices.BinarySearchFunc(m.syms, x, func(s scSym, t uint64) int {
		switch {
		case s.addr < t:
			return -1
		case s.addr > t:
			return 1
		}
		return 0
	})
	if !found {
		i--
	}
	if i < 0 || x-m.syms[i].addr > 0x40000 {
		return "", false
	}
	return m.syms[i].name, true
}

// solveOffset: System.map has link addresses, and the kernel runs a multiple of 64 KiB above them. Every call from user space has
// el0t_64_sync as its outermost kernel frame and el0t_64_sync_handler under it: the offset is the one under which the samples read
// that way. chains are the raw kernel frames of the samples, leaf first.
func (m *scKMap) solveOffset(chains [][]uint64) bool {
	var outerSym, innerSym uint64
	for _, s := range m.syms {
		switch s.name {
		case "el0t_64_sync":
			outerSym = s.addr
		case "el0t_64_sync_handler":
			innerSym = s.addr
		}
	}
	if outerSym == 0 || innerSym == 0 {
		return false
	}
	score := map[uint64]int{}
	for _, c := range chains {
		if len(c) < 2 {
			continue
		}
		outer, inner := c[len(c)-1], c[len(c)-2]
		m.offset = (outer - outerSym) &^ uint64(0xffff)
		o, ok1 := m.lookup(outer)
		i, ok2 := m.lookup(inner)
		if ok1 && ok2 && o == "el0t_64_sync" && i == "el0t_64_sync_handler" {
			score[m.offset]++
		}
	}
	var best uint64
	n, second := 0, 0
	for off, k := range score {
		switch {
		case k > n:
			best, n, second = off, k, n
		case k > second:
			second = k
		}
	}
	if n < 3 || second*2 > n {
		m.offset = 0
		return false
	}
	m.offset = best
	return true
}

// scResolver names kernel frames and counts how each was named.
type scResolver struct {
	m                      *scKMap
	why                    []string // why there is no map, or why one was not used
	byPerf, byMap, unnamed int
}

// scNewResolver takes the two maps as readers (nil: could not be opened).
func scNewResolver(kallsyms, systemMap io.Reader, chains [][]uint64) *scResolver {
	r := &scResolver{}
	if kallsyms != nil {
		if m := scLoadSymbols(kallsyms, "kallsyms"); m != nil {
			r.m = m
			return r
		}
		r.why = append(r.why, "kallsyms reads all zeros or has no symbol")
	} else {
		r.why = append(r.why, "kallsyms could not be opened")
	}
	if systemMap == nil {
		r.why = append(r.why, "System.map could not be opened")
		return r
	}
	m := scLoadSymbols(systemMap, "System.map")
	switch {
	case m == nil:
		r.why = append(r.why, "System.map has no symbol")
	case !m.solveOffset(chains):
		r.why = append(r.why, "the load offset could not be worked out from these samples")
	default:
		r.m = m
	}
	return r
}

// name turns one kernel frame into a name. It never returns the address.
func (r *scResolver) name(f scFrame) string {
	if sym, _, _ := strings.Cut(f.Sym, "+0x"); sym != "" && sym != "[unknown]" && !strings.HasPrefix(sym, "0x") && sym == scRedact(sym) {
		r.byPerf++
		return scClean(sym)
	}
	if r.m != nil {
		if n, ok := r.m.lookup(f.IP); ok {
			r.byMap++
			return scClean(n)
		}
	}
	r.unnamed++
	return scKernelUnnamed
}

// status is the words the folded file carries about kernel names.
func (r *scResolver) status() string {
	state := "ok"
	switch {
	case r.unnamed > 0 && r.byPerf+r.byMap == 0:
		state = "FAILED"
	case r.unnamed > 0:
		state = "incomplete"
	}
	source := "none"
	if r.m != nil {
		source = r.m.source
	}
	return "kernel_names=" + state + " kernel_map=" + source + " kernel_frames_by_perf=" + strconv.Itoa(r.byPerf) +
		" kernel_frames_by_map=" + strconv.Itoa(r.byMap) + " kernel_frames_unnamed=" + strconv.Itoa(r.unnamed)
}
