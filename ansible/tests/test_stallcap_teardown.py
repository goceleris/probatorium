#!/usr/bin/env python3
"""Offline test of ansible/files/stallcap_teardown.py against dummy processes and fixture files (no root, no Linux needed).

The dummies are bash processes whose program name is stallcap-bin or perf and whose command line names a file under the test's own
temporary run folder, as the real ones do. Run: python3 -I ansible/tests/test_stallcap_teardown.py
"""
import gzip
import os
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import unittest
import zlib

HERE = os.path.dirname(os.path.abspath(__file__))
SCRIPT = os.path.join(HERE, "..", "files", "stallcap_teardown.py")
# one line each: ps prints one line per process
ENDS = 'trap "exit 0" INT TERM; while :; do sleep 0.05; done'
STUBBORN = 'trap "" INT TERM; while :; do sleep 0.05; done'
# the dummy helper: on SIGTERM it ends the dummy perf named in perf.pid, then notes that it got to the end
HELPER = ('c=$1; finish() { kill -TERM $(cat "$c/stallcap-perf/perf.pid"); sleep 0.3; : > "$c/helper-ended-cleanly"; exit 0; }; '
          'trap finish TERM; echo $$ > "$c/stallcap-helper.pid"; while :; do sleep 0.05; done')
ADDRESS = re.compile(rb"(?<![0-9A-Fa-f])[Ff]{3}[0-9A-Fa-f]{13}(?![0-9A-Fa-f])")
KADDR = "ffff800080012345"
REPO = os.path.join(HERE, "..", "..")

# What the cluster forensics hold, in the shapes the kernel prints. The two link lines are what our readers need.
LINK_DOWN = "Dec 11 12:00:01 msr1 kernel: r8127 0000:01:00.0 enp1s0: Link is Down"
LINK_UP = "Dec 11 12:00:04 msr1 kernel: r8127 0000:01:00.0 enp1s0: Link is Up - 2.5Gbps/Full"
SPLAT = "\n".join([
    "== kernel log, this boot",
    LINK_DOWN,
    "Dec 11 12:00:02 msr1 kernel: sp : ffff800083a3bd40",
    "Dec 11 12:00:02 msr1 kernel: x29: ffff800083a3bd40 x28: fff00000c0123456 x27: 0000000000000000",
    "Dec 11 12:00:02 msr1 kernel: Unable to handle kernel paging request at virtual address FFF0000012345678",
    "Dec 11 12:00:03 msr1 kernel: Kernel Offset: 0x28b4e6000000 from 0xffff800080000000",
    "Dec 11 12:00:03 msr2 kernel: RSP: 0018:ffffc90000a3bd40 EFLAGS: 00010246",
    LINK_UP,
    "a user pointer 0x0000ffff9a1b2000 and a hash " + "fff0" * 16 + " stay",
]) + "\n"


class Teardown(unittest.TestCase):
    def setUp(self):
        self.top = tempfile.mkdtemp(prefix="sctd-")
        self.root = os.path.join(self.top, "hostroot")  # stands for /root, /tmp ...
        self.run_dir = os.path.join(self.root, "results", "run1")
        self.cell = os.path.join(self.run_dir, "00-col")
        self.sysctl = os.path.join(self.top, "sysctl")
        for d in (self.cell, self.sysctl):
            os.makedirs(d)
        for k, v in [("perf_event_paranoid", "4"), ("kptr_restrict", "1"), ("perf_event_max_sample_rate", "100000"),
                     ("perf_event_mlock_kb", "516"), ("perf_cpu_time_max_percent", "25")]:
            self.write(os.path.join(self.sysctl, k), v)
        self.dpkg = os.path.join(self.top, "dpkg-status")
        self.write(self.dpkg, "x")
        self.mounts = os.path.join(self.top, "mounts")
        self.write(self.mounts, "sysfs /sys sysfs rw 0 0\ndebugfs /sys/kernel/debug debugfs rw 0 0\n")
        self.procs = []

    def tearDown(self):
        for p in self.procs:
            if p.poll() is None:
                p.kill()
            p.wait()
        shutil.rmtree(self.top, ignore_errors=True)  # the test's own temporary folder

    def write(self, path, text):
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "wb") as f:
            f.write(text.encode() if isinstance(text, str) else text)

    def read(self, path):
        with open(path, errors="replace") as f:
            return f.read()

    def td(self, *args, rc=0):
        cmd = [sys.executable, "-I", SCRIPT, *args, "--sysctl-dir", self.sysctl, "--dpkg-status", self.dpkg, "--mounts", self.mounts,
               "--roots", self.root, "--owner-uid", str(os.getuid()), "--grace", "5", "--perf-grace", "2"]
        if "--min-free-gib" not in args:
            cmd += ["--min-free-gib", "0"]
        r = subprocess.run(cmd, capture_output=True, text=True, timeout=120)
        self.assertEqual(r.returncode, rc, r.stdout + r.stderr)
        return r.stdout

    def start(self, **kw):
        return self.td("start", "--run", self.run_dir, "--cell", self.cell, **kw)

    def check(self):
        return self.td("check", "--run", self.run_dir, "--cell", self.cell)

    def spawn(self, argv0, script, *more):
        p = subprocess.Popen([argv0, "-c", script, "x", *more], executable="/bin/bash")
        self.procs.append(p)
        time.sleep(0.4)
        self.assertIsNone(p.poll(), "the dummy did not start")
        return p

    def dummy_perf(self, script=ENDS, run=None):
        run = run or self.run_dir
        return self.spawn("/usr/lib/linux-tools/x/perf", script, os.path.join(run, "00-col", "stallcap-perf", "perf.data"))

    def dummy_capture(self):
        child = self.dummy_perf()
        self.write(os.path.join(self.cell, "stallcap-perf", "perf.pid"), "%d\n" % child.pid)
        helper = self.spawn(os.path.join(self.run_dir, "stallcap-bin"), HELPER, self.cell)
        self.assertEqual(self.read(os.path.join(self.cell, "stallcap-helper.pid")).strip(), str(helper.pid))
        return helper, child

    def verdict(self, out, scope="cell"):
        lines = [x for x in out.splitlines() if x.startswith("STALLCAP-TEARDOWN scope=" + scope)]
        self.assertEqual(len(lines), 1, out)
        return dict(w.split("=", 1) for w in lines[0].split()[1:])

    def fake_fold(self, body='echo "STALLCAP fold column=col kernel_names=ok kernel_map=kallsyms"; echo "STALLFOLD version=1" > "$3/stallcap-col-1.folded.txt"'):
        path = os.path.join(self.top, "fold.sh")
        self.write(path, "#!/bin/sh\n" + body + "\n")
        os.chmod(path, 0o755)
        return path

    def raw_column(self):
        """A column folder as the capture leaves it: helper log, raw dumps, perf's own folders, a trace."""
        self.write(os.path.join(self.cell, "stallcap-helper.log"), "STALLCAP ready\n")
        perf = os.path.join(self.cell, "stallcap-perf")
        for n in ("perf.data.1", "perf.data.2", "keep/perf.data.1", "buildid/x/y", "home/.debug/z", "tmp/t"):
            self.write(os.path.join(perf, n), "raw " + KADDR)
        os.chmod(os.path.join(perf, "perf.data.1"), 0o600)
        self.write(os.path.join(perf, "record.stderr"), "a warning\n")
        self.write(os.path.join(self.cell, "trace-col-1.trace"), "go 1.27 trace")
        return perf

    def no_address_left(self, top):
        for d, _, files in os.walk(top):
            for n in files:
                with open(os.path.join(d, n), "rb") as f:
                    data = f.read()
                if n.endswith(".gz"):
                    data = gzip.decompress(data)
                if n.endswith(".log.z"):
                    data = zlib.decompress(data)
                self.assertIsNone(ADDRESS.search(data), os.path.join(d, n))

    # ----- processes -----

    def test_stop_then_check_passes_and_nothing_runs(self):
        self.start()
        helper, child = self.dummy_capture()
        out = self.td("procs")
        self.assertIn(" ours=2 ", out)
        out = self.td("stop", "--run", self.run_dir, "--cell", self.cell)
        self.assertIn("exited-after-SIGTERM", out)
        helper.wait(10)
        child.wait(10)
        self.assertTrue(os.path.exists(os.path.join(self.cell, "helper-ended-cleanly")), "the helper was not given the chance to end perf")
        self.assertIn(" ours=0 ", self.td("procs"))
        v = self.verdict(self.check())
        self.assertEqual((v["verdict"], v["running"], v["outside"], v["changed"], v["addresses"]), ("PASS", "0", "0", "none", "0"))

    def test_check_kills_a_stubborn_leftover(self):
        self.start()
        p = self.dummy_perf(STUBBORN)
        out = self.check()
        self.assertIn("killed-SIGKILL", out)
        self.assertEqual(p.wait(10), -signal.SIGKILL)
        self.assertEqual(self.verdict(out)["running"], "0")

    def test_a_helper_that_ignores_sigterm_is_killed_by_stop(self):
        p = self.spawn(os.path.join(self.run_dir, "stallcap-bin"), STUBBORN, self.cell)
        self.write(os.path.join(self.cell, "stallcap-helper.pid"), "%d\n" % p.pid)
        self.assertIn("killed-SIGKILL", self.td("stop", "--run", self.run_dir, "--cell", self.cell))
        self.assertEqual(p.wait(10), -signal.SIGKILL)

    def test_only_this_runs_own_processes_are_ever_signalled(self):
        self.start()
        # another run's capture, a process that merely reads this run's files, and a recorded pid reused by something else
        other_run = self.dummy_perf(run=os.path.join(self.root, "results", "run2"))
        reader = self.spawn("/usr/bin/tail", ENDS, os.path.join(self.cell, "stallcap-perf", "record.stderr"))
        reused = self.spawn("innocent", ENDS)
        self.write(os.path.join(self.cell, "stallcap-helper.pid"), "%d\n" % reused.pid)
        self.write(os.path.join(self.cell, "stallcap-perf", "perf.pid"), "%d\n" % other_run.pid)
        self.td("stop", "--run", self.run_dir, "--cell", self.cell)
        out = self.check()
        self.td("cleanup", "--run", self.run_dir)
        self.assertIsNone(other_run.poll(), "another run's perf was signalled")
        self.assertIsNone(reader.poll(), "a process that only names this run's files was signalled")
        self.assertIsNone(reused.poll(), "an unrelated process was signalled")
        v = self.verdict(out)
        self.assertEqual((v["verdict"], v["running"]), ("FAIL", "1"), "the other run's capture is reported")

    # ----- writes, settings, mounts, disk -----

    def test_a_write_outside_the_run_folder_fails(self):
        old = os.path.join(self.root, "perf.data.old")
        self.write(old, "from before the run")
        os.utime(old, (time.time() - 3600,) * 2)
        self.start()
        self.write(os.path.join(self.cell, "stallcap-perfstat.csv"), "inside the run folder is fine")
        self.write(os.path.join(self.root, "something.log"), "a new file of another name is listed, not judged")
        out = self.check()
        self.assertEqual(self.verdict(out)["verdict"], "PASS", out)
        self.assertIn("other root file (listed, not judged) " + os.path.realpath(os.path.join(self.root, "something.log")), out)
        os.makedirs(os.path.join(self.root, ".debug"))
        self.write(os.path.join(self.root, "perf.data"), "x")
        out = self.check()
        v = self.verdict(out)
        self.assertEqual((v["verdict"], v["outside"]), ("FAIL", "2"), out)

    def test_a_deep_write_is_found_by_the_run_check(self):
        self.start()
        for d, name in [("a/b", "perf-12.map"), ("a/b/c/d/e", "perf.data.deep")]:
            self.write(os.path.join(self.root, d, name), "x")
        v = self.verdict(self.check())
        self.assertEqual((v["verdict"], v["outside"]), ("FAIL", "1"), "the per-column check looks three folders deep: a/b/perf-12.map")
        self.td("post", "--run", self.run_dir)
        out = self.read(os.path.join(self.run_dir, "stallcap-final-check.txt"))
        v = self.verdict(out, "run")
        self.assertEqual((v["verdict"], v["outside"]), ("FAIL", "2"), out)
        self.assertIn("all depths", out)

    def test_a_changed_setting_or_package_state_fails(self):
        self.start()
        self.write(os.path.join(self.sysctl, "perf_event_max_sample_rate"), "50000")
        v = self.verdict(self.check())
        self.assertEqual((v["verdict"], v["changed"]), ("FAIL", "perf_event_max_sample_rate"))
        self.write(os.path.join(self.sysctl, "perf_event_max_sample_rate"), "100000")
        os.utime(self.dpkg, (time.time() + 5,) * 2)
        v = self.verdict(self.check())
        self.assertEqual((v["verdict"], v["changed"]), ("FAIL", "dpkg_status_mtime"))

    def test_a_tracefs_that_got_mounted_fails(self):
        self.start()
        self.assertEqual(self.verdict(self.check())["verdict"], "PASS")
        with open(self.mounts, "a") as f:
            f.write("tracefs /sys/kernel/tracing tracefs rw 0 0\n")
        out = self.check()
        v = self.verdict(out)
        self.assertEqual((v["verdict"], v["changed"]), ("FAIL", "tracefs_debugfs_mounts"), out)
        self.assertIn("now=/sys/kernel/debug:debugfs,/sys/kernel/tracing:tracefs  CHANGED", out)
        self.assertIn("tracing_mounts=CHANGED", self.td("cleanup", "--run", self.run_dir))

    def test_too_little_free_disk_refuses_the_capture(self):
        out = self.start(rc=0)
        self.assertIn("verdict=OK", out)
        out = self.td("start", "--run", self.run_dir, "--cell", self.cell, "--min-free-gib", "1000000", rc=3)
        self.assertIn("need_gib=1e+06 verdict=SKIP", out)
        self.assertIn("this column is NOT captured", out)

    def test_no_start_record_is_not_a_pass(self):
        self.assertEqual(self.verdict(self.check())["verdict"], "FAIL")

    # ----- the raw files stay on the host -----

    def test_the_column_check_folds_and_removes_every_raw_file(self):
        self.start()
        perf = self.raw_column()
        out = self.td("check", "--run", self.run_dir, "--cell", self.cell, "--fold-binary", self.fake_fold())
        self.assertEqual(self.verdict(out)["verdict"], "PASS", out)
        self.assertEqual(sorted(os.listdir(perf)), ["record.stderr"], "only perf's stderr stays")
        self.assertIn("raw files removed: 6", out)
        self.assertTrue(os.path.exists(os.path.join(self.cell, "stallcap-col-1.folded.txt")))
        self.assertTrue(os.path.exists(os.path.join(self.cell, "trace-col-1.trace.gz")))
        self.assertIn("STALLCAP-KERNEL-NAMES cell=00-col STALLCAP fold column=col kernel_names=ok", out)

    def test_raw_files_are_removed_when_the_fold_fails(self):
        self.start()
        perf = self.raw_column()
        out = self.td("check", "--run", self.run_dir, "--cell", self.cell, "--fold-binary", self.fake_fold("exit 3"))
        self.assertIn("FAILED (rc=3): there are no call stacks for this column; the raw dumps are removed all the same", out)
        self.assertEqual(sorted(os.listdir(perf)), ["record.stderr"])
        self.no_address_left(self.run_dir)

    def test_the_address_check_fails_the_column_and_removes_what_it_finds(self):
        self.start()
        cell = self.cell
        self.write(os.path.join(cell, "stallcap-col-1.folded.txt"), "STACK tid=1 count=2 stack=do_x;0x%s|main.y\n" % KADDR)
        self.write(os.path.join(cell, "server.log"), "panic at FFFFFFC008012345, sha " + "ffff" * 16 + " user 0xffff9a1b2000\n")
        self.write(os.path.join(cell, "a.txt.gz"), gzip.compress(b"x ffff000012345678 y"))
        self.write(os.path.join(cell, "fine.0.log.z"), zlib.compress(b"x ffff000012345678 y"))
        self.write(os.path.join(cell, "kallsyms"), "%s T _text\n" % KADDR)
        self.write(os.path.join(cell, "broken.gz"), "not gzip")
        out = self.check()
        v = self.verdict(out)
        # four files with an address (folded, server.log, a.txt.gz, fine.0.log.z), one raw file (kallsyms), one unreadable (broken.gz)
        self.assertEqual(v["verdict"], "FAIL", out)
        self.assertEqual(v["addresses"], "6", out)
        self.assertIn("STALLCAP-ADDRCHECK scope=cell verdict=FAIL", out)
        self.assertIn("files_with_address=4", out)
        self.assertIn("unreadable=1", out)
        self.assertFalse(os.path.exists(os.path.join(cell, "kallsyms")))
        self.assertFalse(os.path.exists(os.path.join(cell, "broken.gz")))
        self.no_address_left(self.run_dir)
        log = self.read(os.path.join(cell, "server.log"))
        self.assertIn("panic at [kaddr-removed.], sha " + "ffff" * 16 + " user 0xffff9a1b2000", log, "a longer run and a user address stay")
        self.assertNotIn(KADDR, out, "the check never prints what it found")
        self.assertEqual(self.verdict(self.check())["verdict"], "PASS", "the second look finds the folder clean")

    def test_a_clean_column_passes_the_address_check(self):
        self.start()
        self.write(os.path.join(self.cell, "stallcap-col-1.folded.txt"), "STACK tid=1 count=2 stack=do_x;[kernel-unnamed]|main.y\n")
        out = self.check()
        self.assertIn("STALLCAP-ADDRCHECK scope=cell verdict=PASS", out)

    def test_scan_of_an_upload_folder(self):
        d = os.path.join(self.top, "results")
        self.write(os.path.join(d, "x", "ok.txt"), "nothing here")
        self.assertIn("verdict=PASS", self.td("scan", "--dir", d))
        self.write(os.path.join(d, "x", "bad.txt"), "at " + KADDR)
        self.assertIn("verdict=FAIL", self.td("scan", "--dir", d, rc=1))
        self.no_address_left(d)

    # ----- the ways out that skip the column's own teardown -----

    def test_post_after_an_abort_stops_folds_removes_and_checks(self):
        self.start()
        helper, child = self.dummy_capture()
        perf = self.raw_column()
        self.write(os.path.join(perf, "perf.pid"), "%d\n" % child.pid)
        out = self.td("post", "--run", self.run_dir, "--fold-binary", self.fake_fold())
        helper.wait(10)
        child.wait(10)
        self.assertEqual(sorted(os.listdir(perf)), ["perf.pid", "record.stderr"])
        final = self.read(os.path.join(self.run_dir, "stallcap-final-check.txt"))
        self.assertIn("column 00-col: no check of its own", final)
        self.assertEqual(self.verdict(final, "run")["verdict"], "PASS", out)
        self.assertTrue(os.path.exists(os.path.join(self.run_dir, "stallcap-addrcheck.clear")))
        self.assertEqual(os.stat(os.path.join(perf, "record.stderr")).st_mode & 0o777, 0o644)

    def test_post_delivers_its_check_into_the_results(self):
        self.start()
        dst = os.path.join(self.top, "results", "stallcap-final-check-msr1.txt")
        os.makedirs(os.path.dirname(dst))
        self.assertIn("the check is in the results", self.td("post", "--run", self.run_dir, "--deliver", dst))
        self.assertEqual(self.read(dst), self.read(os.path.join(self.run_dir, "stallcap-final-check.txt")))
        out = self.td("post", "--run", self.run_dir, "--deliver", os.path.join(self.top, "absent", "x.txt"))
        self.assertIn("NOT put into the results", out)

    def test_post_carries_what_each_column_said(self):
        self.start()
        self.write(os.path.join(self.cell, "stallcap-teardown.txt"), "STALLCAP-TEARDOWN scope=cell verdict=PASS running=0\n")
        self.td("post", "--run", self.run_dir)
        self.assertIn("column 00-col: STALLCAP-TEARDOWN scope=cell verdict=PASS", self.read(os.path.join(self.run_dir, "stallcap-final-check.txt")))

    def test_post_checks_even_when_the_fold_cannot_run(self):
        self.start()
        perf = self.raw_column()
        out = self.td("post", "--run", self.run_dir, "--fold-binary", os.path.join(self.top, "absent"))
        self.assertIn("FAILED (failed: FileNotFoundError)", out)
        self.assertEqual(sorted(os.listdir(perf)), ["record.stderr"])
        self.assertTrue(os.path.exists(os.path.join(self.run_dir, "stallcap-final-check.txt")))

    def test_cleanup_prints_one_line(self):
        self.start()
        p = self.dummy_perf(STUBBORN)
        self.raw_column()
        out = self.td("cleanup", "--run", self.run_dir)
        self.assertEqual(len(out.splitlines()), 1, out)
        self.assertRegex(out, r"^STALLCAP-CLEANUP utc=\S+ run=\S+ verdict=PASS running=0 other_perf=0 still_running_after_the_pkills=1 "
                              r"raw_files_removed=6 tracing_mounts=unchanged$")
        self.assertEqual(p.wait(10), -signal.SIGKILL)
        self.assertIn("STALLCAP-CLEANUP", self.read(os.path.join(self.run_dir, "stallcap-final-check.txt")))


class UploadGates(unittest.TestCase):
    """The two public uploads wait for a search that finished clean. These tests remove nothing: their folders stay under TMPDIR."""

    def setUp(self):
        self.top = tempfile.mkdtemp(prefix="scgate-")
        self.out = os.path.join(self.top, "github-output")
        self.locked = []

    def tearDown(self):
        for d in self.locked:
            os.chmod(d, 0o755)

    def write(self, path, data):
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "wb") as f:
            f.write(data.encode() if isinstance(data, str) else data)

    def bytes_of(self, path):
        with open(path, "rb") as f:
            return f.read()

    def outputs(self):
        return self.bytes_of(self.out).decode() if os.path.exists(self.out) else ""

    def run_script(self, action, folder):
        return subprocess.run([sys.executable, "-I", SCRIPT, action, "--dir", folder, "--output", self.out], capture_output=True, text=True, timeout=60)

    def forensics(self):
        d = os.path.join(self.top, "forensics")
        files = {
            "msr1/host-forensics.txt": SPLAT.encode(),
            "msr1/kernel.log": SPLAT.encode(),
            "msr1/samples.jsonl": b'{"t": 1, "note": "at ffff800080012345"}\n{"t": 2}\n',
            "msr1/fine/fine.0001.log.z": zlib.compress(SPLAT.encode(), 1),
            "msa2-server/host-forensics.txt": b"RIP: 0010:do_x+0x1c/0x80\nCR2: ffffffffc0123456\n",
            "collection-status.txt": b"rc: 0\n",
            "ansible-forensics.log": b"PLAY RECAP\n",
        }
        for n, data in files.items():
            self.write(os.path.join(d, n), data)
        return d, files

    def test_forensics_keep_every_file_and_line_and_lose_every_address(self):
        d, files = self.forensics()
        r = self.run_script("redact", d)
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        self.assertIn("STALLCAP-FORENSICS verdict=CLEAN", r.stdout)
        self.assertEqual(self.outputs(), "clean=true\n")
        for n, before in files.items():
            after = self.bytes_of(os.path.join(d, n))
            if n.endswith(".z"):
                before, after = zlib.decompress(before), zlib.decompress(after)
            self.assertEqual(len(after.splitlines()), len(before.splitlines()), n)
            self.assertIsNone(ADDRESS.search(after.replace(b"fff0" * 16, b"")), n)
        text = self.bytes_of(os.path.join(d, "msr1", "host-forensics.txt")).decode().splitlines()
        self.assertIn(LINK_DOWN, text)
        self.assertIn(LINK_UP, text)
        self.assertIn("Dec 11 12:00:02 msr1 kernel: x29: [kaddr-removed.] x28: [kaddr-removed.] x27: 0000000000000000", text)
        self.assertIn("Dec 11 12:00:02 msr1 kernel: Unable to handle kernel paging request at virtual address [kaddr-removed.]", text)
        self.assertIn("Dec 11 12:00:03 msr1 kernel: Kernel Offset: [kaddr-removed.] from 0x[kaddr-removed.]", text)
        self.assertIn("Dec 11 12:00:03 msr2 kernel: RSP: 0018:[kaddr-removed.] EFLAGS: 00010246", text)
        self.assertIn("a user pointer 0x0000ffff9a1b2000 and a hash " + "fff0" * 16 + " stay", text)
        self.assertNotIn("28b4e6", r.stdout + "\n".join(text))
        self.assertNotIn("ffff800083a3bd40", r.stdout, "the script never prints what it found")

    def test_forensics_that_cannot_all_be_done_are_not_cleared_and_nothing_is_removed(self):
        d, files = self.forensics()
        self.write(os.path.join(d, "msr1", "fine", "fine.0002.log.z"), zlib.compress(SPLAT.encode(), 1)[:-6])  # cut short
        r = self.run_script("redact", d)
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        self.assertIn("STALLCAP-FORENSICS verdict=BLOCKED", r.stdout)
        self.assertIn("fine.0002.log.z", r.stdout)
        self.assertEqual(self.outputs(), "")
        for n in list(files) + ["msr1/fine/fine.0002.log.z"]:
            self.assertTrue(os.path.exists(os.path.join(d, n)), n)

    def test_a_link_out_of_the_forensics_is_not_cleared(self):
        d, _ = self.forensics()
        self.write(os.path.join(self.top, "elsewhere.txt"), KADDR)
        os.symlink(os.path.join(self.top, "elsewhere.txt"), os.path.join(d, "msr1", "link.txt"))
        self.assertIn("verdict=BLOCKED", self.run_script("redact", d).stdout)
        self.assertEqual(self.outputs(), "")
        self.assertEqual(self.bytes_of(os.path.join(self.top, "elsewhere.txt")).decode(), KADDR, "the target is not touched")

    def results(self):
        d = os.path.join(self.top, "results")
        self.write(os.path.join(d, "a-first.txt"), "at " + KADDR + "\n")
        self.write(os.path.join(d, "z-last.txt"), "x28: fff00000c0123456\n")
        return d

    def test_results_with_an_address_are_overwritten_then_cleared(self):
        d = self.results()
        r = self.run_script("scan", d)
        self.assertEqual(r.returncode, 1, r.stdout + r.stderr)  # something was found: the step turns the job red
        self.assertIn("STALLCAP-UPLOAD verdict=CLEAN", r.stdout)
        self.assertEqual(self.outputs(), "clean=true\n")
        self.assertEqual(self.bytes_of(os.path.join(d, "a-first.txt")), b"at [kaddr-removed.]\n")
        self.assertEqual(self.bytes_of(os.path.join(d, "z-last.txt")), b"x28: [kaddr-removed.]\n")

    def test_clean_results_are_cleared(self):
        d = os.path.join(self.top, "results")
        self.write(os.path.join(d, "x.txt"), "nothing\n")
        r = self.run_script("scan", d)
        self.assertEqual((r.returncode, self.outputs()), (0, "clean=true\n"), r.stdout + r.stderr)

    def test_no_results_folder_is_cleared(self):
        r = self.run_script("scan", os.path.join(self.top, "absent"))
        self.assertEqual((r.returncode, self.outputs()), (0, "clean=true\n"), r.stdout + r.stderr)

    def killed_part_way(self, action):
        """A named pipe between two files: the script blocks on it after the first, and is killed there."""
        d = self.results()
        os.mkfifo(os.path.join(d, "m-blocks-here"))
        p = subprocess.Popen([sys.executable, "-I", SCRIPT, action, "--dir", d, "--output", self.out], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        try:
            end = time.time() + 30
            while KADDR.encode() in self.bytes_of(os.path.join(d, "a-first.txt")):
                self.assertLess(time.time(), end, "the first file was never reached")
                time.sleep(0.05)
            time.sleep(0.3)
            self.assertIsNone(p.poll(), "the script did not block")
        finally:
            p.kill()
            p.communicate(timeout=30)
        self.assertEqual(p.returncode, -signal.SIGKILL)
        self.assertIn(b"fff00000c0123456", self.bytes_of(os.path.join(d, "z-last.txt")), "the file after the kill was never searched")
        self.assertEqual(self.outputs(), "", "a script killed part way must not clear the upload")

    def test_a_results_scan_killed_part_way_clears_nothing(self):
        self.killed_part_way("scan")

    def test_a_forensics_redaction_killed_part_way_clears_nothing(self):
        self.killed_part_way("redact")

    def test_a_results_scan_that_crashes_clears_nothing(self):
        d = self.results()
        locked = os.path.join(d, "m-locked")
        self.write(os.path.join(locked, "broken.gz"), "not gzip")  # unreadable, and its folder lets nothing be taken out
        os.chmod(locked, 0o555)
        self.locked.append(locked)
        r = self.run_script("scan", d)
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("Traceback", r.stderr)
        self.assertEqual(self.outputs(), "")

    # ----- the workflow itself -----

    def step(self, path, name):
        """The text of one step of a workflow or composite action, from its name to the next step."""
        with open(os.path.join(REPO, path)) as f:
            text = f.read()
        a = text.index("- name: " + name)
        indent = a - text.rindex("\n", 0, a) - 1
        b = text.find("\n" + " " * indent + "- ", a)
        return text[a:b if b > 0 else len(text)]

    def command(self, block):
        """The shell text of a step's run:."""
        lines = block.splitlines()
        i = next(n for n, x in enumerate(lines) if x.strip().startswith("run:"))
        first = lines[i].split("run:", 1)[1].strip()
        if first != "|":
            return first
        base = len(lines[i]) - len(lines[i].lstrip())
        body = []
        for x in lines[i + 1:]:
            if x.strip() and len(x) - len(x.lstrip()) <= base:
                break
            body.append(x[base + 2:])
        return "\n".join(body)

    def run_step(self, command):
        work = os.path.join(self.top, "work")
        os.makedirs(os.path.join(work, "ansible", "files"), exist_ok=True)
        shutil.copy(SCRIPT, os.path.join(work, "ansible", "files"))
        # stands for coreutils timeout, which not every machine that runs this test has: drops its options and runs the command
        shim = os.path.join(self.top, "bin", "timeout")
        self.write(shim, '#!/bin/sh\n[ "$1" = -k ] && shift 2\nshift\nexec "$@"\n')
        os.chmod(shim, 0o755)
        env = dict(os.environ, GITHUB_OUTPUT=self.out, PATH=os.path.dirname(shim) + os.pathsep + os.environ["PATH"])
        return subprocess.run(["bash", "-eo", "pipefail", "-c", command], cwd=work, env=env, capture_output=True, text=True, timeout=60), work

    def test_the_results_upload_waits_for_the_scan(self):
        bench = os.path.join(".github", "workflows", "benchmark-tier.yml")
        scan = self.step(bench, "Search the results for a kernel address")
        self.assertIn("id: stallcap_scan", scan)
        self.assertIn("timeout-minutes: 15", scan)
        upload = self.step(bench, "Upload results")
        self.assertIn("\n        if: always() && (!contains(github.event.inputs.cells, '/ph2c') || steps.stallcap_scan.outputs.clean == 'true')\n", upload)
        said = self.step(bench, "Say that the results are not uploaded")
        self.assertIn("steps.stallcap_scan.outputs.clean != 'true'", said)
        self.assertIn("::error::", said)
        self.write(os.path.join(self.top, "work", "results", "k.log"), "sp : " + KADDR + "\n")
        r, work = self.run_step(self.command(scan))
        self.assertEqual((r.returncode, self.outputs()), (1, "clean=true\n"), r.stdout + r.stderr)
        self.assertEqual(self.bytes_of(os.path.join(work, "results", "k.log")), b"sp : [kaddr-removed.]\n")

    def test_the_forensics_upload_waits_for_the_redaction(self):
        action = os.path.join(".github", "actions", "cluster-runner-down", "action.yml")
        redact = self.step(action, "Overwrite kernel addresses in the forensics")
        self.assertIn("id: forensics-redact", redact)
        self.assertIn("inputs.redact-kernel-addresses == 'true'", redact)
        self.assertTrue(self.command(redact).startswith("timeout -k 10 300 python3 "), "the redaction is bounded: the teardown job has 15 minutes")
        upload = self.step(action, "Upload cluster forensics")
        self.assertIn("if: always() && inputs.collect-forensics != 'false' && (inputs.redact-kernel-addresses != 'true' || steps.forensics-redact.outputs.clean == 'true')", upload)
        self.assertIn("::error::", self.step(action, "Say that the forensics are not uploaded"))
        with open(os.path.join(REPO, action)) as f:
            text = f.read()
        self.assertLess(text.index("name: Collect post-hoc host forensics"), text.index("name: Overwrite kernel addresses in the forensics"))
        self.assertLess(text.index("name: Overwrite kernel addresses in the forensics"), text.index("name: Upload cluster forensics"))
        self.assertEqual(text.count("name: cluster-forensics-"), 1, "there is one upload of the forensics")
        with open(os.path.join(REPO, ".github", "workflows", "benchmark-tier.yml")) as f:
            self.assertIn("\n          redact-kernel-addresses: ${{ contains(github.event.inputs.cells, '/ph2c') }}\n", f.read())
        self.write(os.path.join(self.top, "work", "forensics", "msr1", "kernel.log"), SPLAT)
        r, work = self.run_step(self.command(redact))
        self.assertEqual((r.returncode, self.outputs()), (0, "clean=true\n"), r.stdout + r.stderr)
        self.assertIn(LINK_DOWN.encode(), self.bytes_of(os.path.join(work, "forensics", "msr1", "kernel.log")))


if __name__ == "__main__":
    unittest.main(verbosity=2)
