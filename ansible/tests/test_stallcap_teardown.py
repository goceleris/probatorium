#!/usr/bin/env python3
"""Offline test of ansible/files/stallcap_teardown.py against dummy processes (no root, no Linux needed).

The dummies are small Python processes whose command lines carry the markers, with test-only suffixes so that nothing else on the
machine can match. Run: python3 -I ansible/tests/test_stallcap_teardown.py
"""
import gzip
import os
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
SCRIPT = os.path.join(HERE, "..", "files", "stallcap_teardown.py")
TAG = "T%d" % os.getpid()
BIN, PERF = "stallcap-bin-" + TAG, "stallcap-perf-" + TAG

# The dummy helper: writes its pid file, starts a dummy perf child, and on SIGTERM sends the child SIGINT, waits, exits.
HELPER = """
import os, signal, subprocess, sys, time
cell, perf_marker, child_code = sys.argv[3], sys.argv[4], sys.argv[5]
child = subprocess.Popen([sys.executable, "-c", child_code, perf_marker, "record"])
os.makedirs(os.path.join(cell, "stallcap-perf"), exist_ok=True)
open(os.path.join(cell, "stallcap-perf", "perf.pid"), "w").write("%d\\n" % child.pid)
def term(*a):
    child.send_signal(signal.SIGINT)
    child.wait(5)
    open(os.path.join(cell, "helper-ended-cleanly"), "w").close()
    sys.exit(0)
signal.signal(signal.SIGTERM, term)
open(os.path.join(cell, "stallcap-helper.pid"), "w").write("%d\\n" % os.getpid())
while True:
    time.sleep(0.1)
"""
CHILD = "import signal, sys, time\nsignal.signal(signal.SIGINT, lambda *a: sys.exit(0))\nwhile True: time.sleep(0.1)\n"
STUBBORN = "import signal, time\nsignal.signal(signal.SIGINT, signal.SIG_IGN)\nsignal.signal(signal.SIGTERM, signal.SIG_IGN)\nwhile True: time.sleep(0.1)\n"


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
        self.procs = []

    def tearDown(self):
        for p in self.procs:
            if p.poll() is None:
                p.kill()
            p.wait()
        # any grandchild left by a failed test
        for line in subprocess.run(["ps", "-axww", "-o", "pid=,command="], capture_output=True, text=True).stdout.splitlines():
            pid, _, cmd = line.strip().partition(" ")
            if TAG in cmd and int(pid) != os.getpid():
                try:
                    os.kill(int(pid), signal.SIGKILL)
                except OSError:
                    pass
        shutil.rmtree(self.top, ignore_errors=True)  # the test's own temporary folder

    def write(self, path, text):
        with open(path, "w") as f:
            f.write(text)

    def read(self, path):
        with open(path) as f:
            return f.read()

    def td(self, *args):
        cmd = [sys.executable, "-I", SCRIPT, *args, "--markers", BIN + "," + PERF, "--sysctl-dir", self.sysctl, "--dpkg-status", self.dpkg,
               "--roots", self.root, "--owner-uid", str(os.getuid()), "--grace", "5", "--perf-grace", "2"]
        r = subprocess.run(cmd, capture_output=True, text=True, timeout=120)
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        return r.stdout

    def dummy_helper(self):
        # argv: python -c HELPER <bin marker> -stallcap-helper <cell> <perf marker> <child code>
        p = subprocess.Popen([sys.executable, "-c", HELPER, BIN, "-stallcap-helper", self.cell, PERF, CHILD])
        self.procs.append(p)
        end = time.time() + 15
        while not os.path.exists(os.path.join(self.cell, "stallcap-helper.pid")) or not self.read(os.path.join(self.cell, "stallcap-helper.pid")).strip():
            self.assertLess(time.time(), end, "the dummy helper did not start")
            time.sleep(0.05)
        time.sleep(0.3)
        return p

    def verdict(self, out):
        lines = [x for x in out.splitlines() if x.startswith("STALLCAP-TEARDOWN ")]
        self.assertEqual(len(lines), 1, out)
        return dict(w.split("=", 1) for w in lines[0].split()[1:])

    def test_stop_then_check_passes_and_nothing_runs(self):
        self.td("start", "--run", self.run_dir, "--cell", self.cell)
        helper = self.dummy_helper()
        self.assertIn("STALLCAP-PROCS", out := self.td("procs"))
        self.assertIn(" ours=2 ", out)
        out = self.td("stop", "--cell", self.cell)
        self.assertIn("exited-after-SIGTERM", out)
        helper.wait(10)
        self.assertTrue(os.path.exists(os.path.join(self.cell, "helper-ended-cleanly")), "the helper was not given the chance to end perf")
        self.assertIn(" ours=0 ", self.td("procs"))
        v = self.verdict(self.td("check", "--run", self.run_dir, "--cell", self.cell))
        self.assertEqual((v["verdict"], v["running"], v["outside"], v["changed"]), ("PASS", "0", "0", "none"))

    def test_check_kills_a_stubborn_leftover(self):
        self.td("start", "--run", self.run_dir, "--cell", self.cell)
        p = subprocess.Popen([sys.executable, "-c", STUBBORN, PERF, "record"])
        self.procs.append(p)
        time.sleep(0.5)
        out = self.td("check", "--run", self.run_dir, "--cell", self.cell)
        self.assertIn("killed-SIGKILL", out)
        self.assertEqual(p.wait(10), -signal.SIGKILL)
        self.assertEqual(self.verdict(out)["running"], "0")

    def test_a_helper_that_ignores_sigterm_is_killed_by_stop(self):
        p = subprocess.Popen([sys.executable, "-c", STUBBORN, BIN])
        self.procs.append(p)
        time.sleep(0.5)
        self.write(os.path.join(self.cell, "stallcap-helper.pid"), "%d\n" % p.pid)
        self.assertIn("killed-SIGKILL", self.td("stop", "--cell", self.cell))
        self.assertEqual(p.wait(10), -signal.SIGKILL)

    def test_a_reused_pid_is_not_signalled(self):
        # a pid file that names a process without the marker: it must survive
        p = subprocess.Popen([sys.executable, "-c", CHILD, "innocent-" + TAG])
        self.procs.append(p)
        time.sleep(0.5)
        self.write(os.path.join(self.cell, "stallcap-helper.pid"), "%d\n" % p.pid)
        os.makedirs(os.path.join(self.cell, "stallcap-perf"))
        self.write(os.path.join(self.cell, "stallcap-perf", "perf.pid"), "%d\n" % p.pid)
        self.td("start", "--run", self.run_dir)
        self.td("stop", "--cell", self.cell)
        v = self.verdict(self.td("check", "--run", self.run_dir, "--cell", self.cell))
        self.assertIsNone(p.poll(), "an unrelated process was killed")
        self.assertEqual(v["verdict"], "PASS")

    def test_a_write_outside_the_run_folder_fails(self):
        old = os.path.join(self.root, "perf.data.old")
        self.write(old, "from before the run")
        os.utime(old, (time.time() - 3600,) * 2)
        self.td("start", "--run", self.run_dir)
        self.write(os.path.join(self.cell, "stallcap-perfstat.csv"), "inside the run folder is fine")
        self.write(os.path.join(self.root, "something.log"), "a new file of another name is listed, not judged")
        out = self.td("check", "--run", self.run_dir, "--cell", self.cell)
        self.assertEqual(self.verdict(out)["verdict"], "PASS", out)
        self.assertIn("other root file (listed, not judged) " + os.path.realpath(os.path.join(self.root, "something.log")), out)
        os.makedirs(os.path.join(self.root, ".debug"))
        self.write(os.path.join(self.root, "perf.data"), "x")
        out = self.td("check", "--run", self.run_dir, "--cell", self.cell)
        v = self.verdict(out)
        self.assertEqual((v["verdict"], v["outside"]), ("FAIL", "2"), out)
        self.assertIn("OUTSIDE " + os.path.realpath(os.path.join(self.root, "perf.data")), out)

    def test_a_deep_write_is_found_by_the_run_check(self):
        self.td("start", "--run", self.run_dir)
        for d, name in [("a/b", "perf-12.map"), ("a/b/c/d/e", "perf.data.deep")]:
            os.makedirs(os.path.join(self.root, d), exist_ok=True)
            self.write(os.path.join(self.root, d, name), "x")
        v = self.verdict(self.td("check", "--run", self.run_dir, "--cell", self.cell))
        self.assertEqual((v["verdict"], v["outside"]), ("FAIL", "1"), "the per-column check looks three folders deep: a/b/perf-12.map")
        self.td("post", "--run", self.run_dir, "--kallsyms", os.path.join(self.top, "absent"), "--boot-dir", self.top)
        out = self.read(os.path.join(self.run_dir, "stallcap-final-check.txt"))
        v = self.verdict(out)
        self.assertEqual((v["verdict"], v["outside"]), ("FAIL", "2"), out)
        self.assertIn("all depths", out)

    def test_a_changed_setting_or_package_state_fails(self):
        self.td("start", "--run", self.run_dir)
        self.write(os.path.join(self.sysctl, "perf_event_max_sample_rate"), "50000")
        v = self.verdict(self.td("check", "--run", self.run_dir, "--cell", self.cell))
        self.assertEqual((v["verdict"], v["changed"]), ("FAIL", "perf_event_max_sample_rate"))
        self.write(os.path.join(self.sysctl, "perf_event_max_sample_rate"), "100000")
        os.utime(self.dpkg, (time.time() + 5,) * 2)
        v = self.verdict(self.td("check", "--run", self.run_dir, "--cell", self.cell))
        self.assertEqual((v["verdict"], v["changed"]), ("FAIL", "dpkg_status_mtime"))

    def test_no_start_record_is_not_a_pass(self):
        self.assertEqual(self.verdict(self.td("check", "--run", self.run_dir, "--cell", self.cell))["verdict"], "FAIL")

    def test_post_folds_compresses_checks_and_makes_readable(self):
        self.td("start", "--run", self.run_dir, "--cell", self.cell)
        perf = os.path.join(self.cell, "stallcap-perf")
        os.makedirs(perf)
        self.write(os.path.join(self.cell, "stallcap-helper.log"), "STALLCAP ready\n")
        for n in ("perf.data.1", "perf.data.2.notar"):
            self.write(os.path.join(perf, n), "raw")
            os.chmod(os.path.join(perf, n), 0o600)
        self.write(os.path.join(self.cell, "trace-col-1.trace"), "trace")
        fold = os.path.join(self.top, "fold.sh")
        self.write(fold, '#!/bin/sh\necho "fold $@"\n')
        os.chmod(fold, 0o755)
        boot = os.path.join(self.top, "boot")
        os.makedirs(boot)
        self.write(os.path.join(boot, "System.map-" + os.uname().release), "ffff800080000000 T _text\n")
        ks = os.path.join(self.top, "kallsyms")
        self.write(ks, "0000000000000000 T _text\n")
        out = self.td("post", "--run", self.run_dir, "--fold-binary", fold, "--kallsyms", ks, "--boot-dir", boot)
        self.assertIn("-stallcap-fold -cell " + self.cell, self.read(os.path.join(self.cell, "stallcap-fold.log")))
        self.assertTrue(os.path.exists(os.path.join(perf, "perf.data.1.gz")))
        self.assertTrue(os.path.exists(os.path.join(perf, "perf.data.2.notar")), "a set-aside dump is left as it is")
        self.assertTrue(os.path.exists(os.path.join(self.cell, "trace-col-1.trace.gz")))
        with gzip.open(os.path.join(self.run_dir, "stallcap-kernel", "System.map.gz"), "rt") as f:
            self.assertIn("_text", f.read())
        self.assertEqual(os.stat(os.path.join(perf, "perf.data.2.notar")).st_mode & 0o777, 0o644)
        final = self.read(os.path.join(self.run_dir, "stallcap-final-check.txt"))
        self.assertEqual(self.verdict(final)["scope"], "run")
        self.assertEqual(self.verdict(final)["verdict"], "PASS", out)

    def test_post_checks_even_when_the_fold_cannot_run(self):
        self.td("start", "--run", self.run_dir, "--cell", self.cell)
        self.write(os.path.join(self.cell, "stallcap-helper.log"), "STALLCAP ready\n")
        out = self.td("post", "--run", self.run_dir, "--fold-binary", os.path.join(self.top, "absent"),
                      "--kallsyms", os.path.join(self.top, "absent"), "--boot-dir", self.top)
        self.assertIn("fold failed", out)
        self.assertTrue(os.path.exists(os.path.join(self.run_dir, "stallcap-final-check.txt")))


if __name__ == "__main__":
    unittest.main(verbosity=2)
