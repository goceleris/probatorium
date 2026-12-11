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
ADDRESS = re.compile(rb"(?<![0-9A-Fa-f])[Ff]{4}[0-9A-Fa-f]{12}(?![0-9A-Fa-f])")
KADDR = "ffff800080012345"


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


if __name__ == "__main__":
    unittest.main(verbosity=2)
