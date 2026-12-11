package main

// The portable parts of the helper: file names, perf command lines and /proc parsing. The helper itself is stallcap_helper_linux.go.

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
)

// Every path the capture creates carries one of the two markers "stallcap-bin" (the helper's copy of this binary, in the run folder) and
// "stallcap-perf" (perf's output folder and perf stat's file), so that the teardown (ansible/files/stallcap_teardown.py) finds both
// processes by their command lines. The helper's binary is NOT under competitors/: the harness's own sweep kills that name.
const (
	scPerfDirName   = "stallcap-perf"
	scPerfStatName  = "stallcap-perfstat.csv"
	scHelperPIDName = "stallcap-helper.pid"
	scHelperLogName = "stallcap-helper.log"
	scPerfPIDName   = "perf.pid" // inside stallcap-perf/: one pid per line
	scModeOverwrite = "overwrite"
	scModeRolling   = "rolling"
)

// scRecordArgs is the perf record command line. overwrite: a 2 MiB ring per CPU kept in memory and written on SIGUSR2. rolling (the
// fallback when the control signal produces no file): a new file every 5 s, six kept.
func scRecordArgs(mode, perfDir string) []string {
	a := []string{"record", "-a", "-e", "cpu-clock", "-F", "299", "-g", "-k", "CLOCK_MONOTONIC", "-m", "2M"}
	if mode == scModeOverwrite {
		a = append(a, "--overwrite", "--tail-synthesize", "--switch-output=signal", "--switch-max-files=16")
	} else {
		a = append(a, "--switch-output=5s", "--switch-max-files=6")
	}
	return append(a, "-N", "-o", filepath.Join(perfDir, "perf.data"))
}

// scStatArgs is the perf stat command line: counts per 100 ms for the SUT process, SIGURG (signal 23) generated and delivered.
func scStatArgs(pid int, outPath string) []string {
	return []string{"stat", "-I", "100", "-x", ",", "-p", strconv.Itoa(pid), "-o", outPath,
		"-e", "signal:signal_generate", "--filter", "sig == 23",
		"-e", "signal:signal_deliver", "--filter", "sig == 23",
		"-e", "context-switches,cpu-migrations,page-faults,irq:softirq_entry"}
}

// scStatSoftwareArgs is the fallback when the host's perf stat refuses the filtered tracepoints: no SIGURG count then, and the
// reader says that the rate is unchecked.
func scStatSoftwareArgs(pid int, outPath string) []string {
	return []string{"stat", "-I", "100", "-x", ",", "-p", strconv.Itoa(pid), "-o", outPath, "-e", "context-switches,cpu-migrations,page-faults"}
}

// scPerfEnv keeps everything perf might write inside the cell folder: its home (so no /root/.debug and no /root/.perfconfig), its
// build-id folder and its temporary files.
func scPerfEnv(base []string, perfDir string) []string {
	var out []string
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "HOME", "PERF_BUILDID_DIR", "TMPDIR", "LC_ALL", "PERF_CONFIG":
			continue
		}
		out = append(out, kv)
	}
	return append(out, "HOME="+filepath.Join(perfDir, "home"), "PERF_BUILDID_DIR="+filepath.Join(perfDir, "buildid"),
		"TMPDIR="+filepath.Join(perfDir, "tmp"), "LC_ALL=C")
}

// scTask is one line of /proc/<pid>/task/<tid>/stat.
type scTask struct {
	Tid          int
	Comm         string
	State        string
	UTime, STime uint64
	CPU          int
}

func scParseStat(s string) (scTask, error) {
	var t scTask
	open, close_ := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || close_ < open {
		return t, errors.New("stat: no comm")
	}
	tid, err := strconv.Atoi(strings.TrimSpace(s[:open]))
	if err != nil {
		return t, err
	}
	f := strings.Fields(s[close_+1:])
	if len(f) < 37 {
		return t, errors.New("stat: short")
	}
	t.Tid, t.Comm, t.State = tid, s[open+1:close_], f[0]
	t.UTime, _ = strconv.ParseUint(f[11], 10, 64) // field 14
	t.STime, _ = strconv.ParseUint(f[12], 10, 64) // field 15
	t.CPU, _ = strconv.Atoi(f[36])                // field 39
	return t, nil
}

// scStatusFields picks the signal masks and the switch counts out of /proc/<pid>/task/<tid>/status, in a fixed order.
func scStatusFields(s string) string {
	m := map[string]string{}
	for _, ln := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(ln, ":")
		if ok {
			m[k] = strings.TrimSpace(v)
		}
	}
	return "sigpnd=" + scSignals(m["SigPnd"]) + " shdpnd=" + scSignals(m["ShdPnd"]) + " sigblk=" + scSignals(m["SigBlk"]) +
		" vol=" + m["voluntary_ctxt_switches"] + " invol=" + m["nonvoluntary_ctxt_switches"]
}

// scSignals turns a signal mask into its signal numbers ("23", "1,2,15", "-" for none). A mask printed as 16 hex digits can look
// like a kernel address, and the check over the upload set would have to let it through.
func scSignals(mask string) string {
	v, err := strconv.ParseUint(mask, 16, 64)
	if err != nil {
		return "?"
	}
	var out []string
	for i := 0; i < 64; i++ {
		if v&(1<<i) != 0 {
			out = append(out, strconv.Itoa(i+1))
		}
	}
	if len(out) == 0 {
		return "-"
	}
	return strings.Join(out, ",")
}

// scSyscallNumber is the first word of /proc/<tid>/syscall: the number, "running" or "-1". The arguments are left out.
func scSyscallNumber(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return "?"
}

// scTracefsMounted says whether /proc/mounts lists a tracefs.
func scTracefsMounted(mounts string) bool {
	for _, ln := range strings.Split(mounts, "\n") {
		if f := strings.Fields(ln); len(f) >= 3 && f[2] == "tracefs" {
			return true
		}
	}
	return false
}

// scNewFiles lists what is in now and not in before.
func scNewFiles(before, now []string) []string {
	seen := map[string]bool{}
	for _, f := range before {
		seen[f] = true
	}
	var out []string
	for _, f := range now {
		if !seen[f] {
			out = append(out, f)
		}
	}
	return out
}
