package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The same test the teardown script applies to the upload set.
var scKernelAddrInText = regexp.MustCompile(`(?i)(^|[^0-9a-f])ffff[0-9a-f]{12}($|[^0-9a-f])`)

func TestStallcapRedact(t *testing.T) {
	for in, want := range map[string]string{
		"at 0xffff800080012345 in":                                        "at 0x[kaddr-removed.] in",
		"FFFFFFFF81000000":                                                "[kaddr-removed.]",
		"a ffff000000000001,ffffffc008012345":                             "a [kaddr-removed.],[kaddr-removed.]",
		"user 0xffff9a1b2000 stays":                                       "user 0xffff9a1b2000 stays", // 12 digits: a user address
		"sha256=ffff800080012345ffff800080012345ffff800080012345ffff8000": "sha256=ffff800080012345ffff800080012345ffff800080012345ffff8000",
		"": "",
	} {
		if got := scRedact(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
	if len(scRedacted) != 16 {
		t.Error("the replacement must keep the length")
	}
}

// the link addresses of a made-up kernel, and where it "runs"
var scTestSyms = []struct {
	a    uint64
	name string
}{
	{0xffff800080011580, "el0t_64_sync"}, {0xffff800080020040, "el0t_64_sync_handler"},
	{0xffff800080030000, "do_notify_resume"}, {0xffff800080040000, "el0_svc"},
}

const scTestOffset = uint64(0x2b1c30000)

func scTestMap(offset uint64, zero bool) string {
	var b strings.Builder
	for _, s := range scTestSyms {
		a := s.a + offset
		if zero {
			a = 0
		}
		fmt.Fprintf(&b, "%016x T %s\n", a, s.name)
	}
	return b.String()
}

func scTestChain() []uint64 { // leaf first, as perf prints it
	return []uint64{scTestSyms[2].a + scTestOffset + 8, scTestSyms[3].a + scTestOffset + 8, scTestSyms[1].a + scTestOffset + 8, scTestSyms[0].a + scTestOffset + 8}
}

func scNames(r *scResolver, chain []uint64) string {
	var o []string
	for _, ip := range chain {
		o = append(o, r.name(scFrame{IP: ip, Sym: "[unknown]"}))
	}
	return strings.Join(o, ";")
}

const scWantNames = "do_notify_resume;el0_svc;el0t_64_sync_handler;el0t_64_sync"

func TestStallcapKernelNamesFromKallsyms(t *testing.T) {
	r := scNewResolver(strings.NewReader(scTestMap(scTestOffset, false)), nil, nil)
	if got := scNames(r, scTestChain()); got != scWantNames {
		t.Fatal(got, r.why)
	}
	if s := r.status(); s != "kernel_names=ok kernel_map=kallsyms kernel_frames_by_perf=0 kernel_frames_by_map=4 kernel_frames_unnamed=0" {
		t.Fatal(s)
	}
	// what perf named is taken from perf, without an offset into the symbol
	if n := r.name(scFrame{IP: 0xffff800080012345, Sym: "tcp_sendmsg+0x44"}); n != "tcp_sendmsg" {
		t.Fatal(n)
	}
	// perf printing a number in the symbol column does not get through
	if n := r.name(scFrame{IP: 1 << 63, Sym: "0xffff800080012345"}); n != scKernelUnnamed {
		t.Fatal(n)
	}
}

// kptr_restrict=2: kallsyms reads all zeros; System.map has link addresses and the offset comes from the samples.
func TestStallcapKernelNamesFromSystemMap(t *testing.T) {
	chains := [][]uint64{scTestChain(), scTestChain(), scTestChain()}
	r := scNewResolver(strings.NewReader(scTestMap(0, true)), strings.NewReader(scTestMap(0, false)), chains)
	if got := scNames(r, scTestChain()); got != scWantNames {
		t.Fatal(got, r.why)
	}
	s := r.status()
	if !strings.Contains(s, "kernel_names=ok kernel_map=System.map ") || strings.Contains(s, "2b1c3") {
		t.Fatalf("status must name the map and never the offset: %s", s)
	}
}

func TestStallcapKernelNamesFailWithoutAddresses(t *testing.T) {
	for name, r := range map[string]*scResolver{
		"no map at all":       scNewResolver(nil, nil, nil),
		"zeros, no systemmap": scNewResolver(strings.NewReader(scTestMap(0, true)), nil, nil),
		"too few samples":     scNewResolver(nil, strings.NewReader(scTestMap(0, false)), [][]uint64{scTestChain()}),
	} {
		got := scNames(r, scTestChain())
		if got != strings.TrimSuffix(strings.Repeat(scKernelUnnamed+";", 4), ";") || len(r.why) == 0 || !strings.HasPrefix(r.status(), "kernel_names=FAILED ") {
			t.Errorf("%s: %s %v %s", name, got, r.why, r.status())
		}
	}
}

// A whole fold where nothing can be named: the files say so, and hold no kernel address anywhere.
func TestStallcapFoldNeverWritesAKernelAddress(t *testing.T) {
	cell := filepath.Join(t.TempDir(), "00-col")
	perf := filepath.Join(cell, scPerfDirName)
	_ = os.MkdirAll(perf, 0o755)
	_ = os.WriteFile(filepath.Join(cell, scHelperLogName), []byte(scFixtureLog), 0o644)
	_ = os.WriteFile(filepath.Join(perf, "perf.data.d"), nil, 0o644)
	var text strings.Builder
	for i := 0; i < 60; i++ {
		var frames []string
		for _, ip := range scTestChain() {
			frames = append(frames, fmt.Sprintf("%x [unknown] ([kernel.kallsyms])", ip))
		}
		text.WriteString(scPS("celeris_j1xpc", 100, 101, 3, int64(30e9)+int64(i)*5e6, frames...))
		text.WriteString(scPS("ksoftirqd/3", 33, 33, 3, int64(30e9)+int64(i)*5e6+7, frames...))
	}
	script := func(string) (io.ReadCloser, func() error, error) {
		return io.NopCloser(strings.NewReader(text.String())), func() error { return nil }, nil
	}
	var logs []string
	say := func(f string, a ...any) { logs = append(logs, fmt.Sprintf(f, a...)) }
	if err := scFoldCell(cell, script, nil, scMaps{filepath.Join(cell, "absent"), filepath.Join(cell, "absent")}, say); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(cell, "*.folded.txt"))
	if len(files) != 2 {
		t.Fatal("folded files:", files)
	}
	all := strings.Join(logs, "\n")
	for _, f := range files {
		b, _ := os.ReadFile(f)
		all += string(b)
		if !strings.Contains(string(b), "kernel_names=FAILED ") || !strings.Contains(string(b), "KERNEL-NAMES FAILED frames_unnamed=") {
			t.Errorf("%s does not say that naming failed:\n%s", filepath.Base(f), b)
		}
	}
	if scKernelAddrInText.MatchString(all) {
		t.Errorf("a kernel address was written:\n%s", all)
	}
	if !strings.Contains(all, "KERNEL NAMES FAILED") {
		t.Error("the fold log does not say it")
	}
}
