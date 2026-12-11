#!/usr/bin/env python3
"""Offline test: the capture's teardown happens on every way out of the bench's cell loop.

The play is the REAL "Run interleaved bench" play cut out of ansible/bench.yml, with the real tasks/stallcap_exit.yml, the real
ansible/stallcap-exit.yml (the workflow's step for what the play cannot do) and the real teardown script. Only the cell (tasks/run_bench_cell.yml) is a stand-in that succeeds, fails, or drops its connection on request.
Both hosts are this machine over the local connection: nothing is reached over a network. Needs ansible-playbook on PATH.

Run: python3 -I ansible/tests/test_stallcap_exit_play.py
"""
import os
import shutil
import subprocess
import sys
import tempfile
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
ANSIBLE = os.path.join(HERE, "..")


def ansible_python():
    """The interpreter ansible itself runs on (its modules may not support the newest system Python)."""
    exe = shutil.which("ansible-playbook")
    with open(exe, "rb") as f:
        first = f.readline().decode(errors="replace").strip()
    return first[2:] if first.startswith("#!") and os.path.exists(first[2:]) else sys.executable

CELL = """---
- name: stand-in cell
  ansible.builtin.debug:
    msg: "cell {{ cell.1 }}"
- name: stand-in failure
  ansible.builtin.fail:
    msg: this cell fails
  when: inventory_hostname == (fail_host | default(""))
- name: stand-in drop of the connection
  ansible.builtin.raw: echo MAKE-UNREACHABLE
  when: inventory_hostname == (drop_host | default(""))
- name: a task after the failure point
  ansible.builtin.debug:
    msg: "after"
"""

PLUGIN = '''
from ansible.errors import AnsibleConnectionFailure
from ansible.plugins.connection.local import Connection as LocalConnection

DOCUMENTATION = """
    name: dropping
    short_description: the local connection, which drops on request (test only)
    description: test only
    options: {}
"""


class Connection(LocalConnection):
    transport = "dropping"

    def exec_command(self, cmd, in_data=None, sudoable=True):
        if "MAKE-UNREACHABLE" in cmd:
            raise AnsibleConnectionFailure("the test drops the connection here")
        return super().exec_command(cmd, in_data=in_data, sudoable=sudoable)
'''


class ExitPlay(unittest.TestCase):
    def setUp(self):
        self.top = tempfile.mkdtemp(prefix="scplay-")
        self.run_dir = os.path.join(self.top, "results-on-host", "run1")
        self.cell = os.path.join(self.run_dir, "00-ph2c-x")
        self.results = os.path.join(self.top, "results-uploaded")
        play_dir = os.path.join(self.top, "ansible")
        for d in (self.cell, self.results, os.path.join(play_dir, "tasks"), os.path.join(play_dir, "connection_plugins"),
                  os.path.join(self.top, "hostroot")):
            os.makedirs(d)
        with open(os.path.join(ANSIBLE, "bench.yml")) as f:
            bench = f.read()
        a, b = bench.index("- name: Run interleaved bench"), bench.index("- name: Collect bench artefacts")
        self.write(os.path.join(play_dir, "play.yml"), bench[a:b])
        shutil.copy(os.path.join(ANSIBLE, "tasks", "stallcap_exit.yml"), os.path.join(play_dir, "tasks"))
        shutil.copy(os.path.join(ANSIBLE, "stallcap-exit.yml"), play_dir)
        os.makedirs(os.path.join(self.top, "bench-root"))
        self.write(os.path.join(self.top, "bench-root", ".stallcap-run-dir"), self.run_dir + "\n")
        self.write(os.path.join(play_dir, "tasks", "run_bench_cell.yml"), CELL)
        self.write(os.path.join(play_dir, "connection_plugins", "dropping.py"), PLUGIN)
        self.write(os.path.join(play_dir, "ansible.cfg"),
                   "[defaults]\nconnection_plugins = %s\nretry_files_enabled = False\n" % os.path.join(play_dir, "connection_plugins"))
        self.write(os.path.join(play_dir, "inventory.ini"),
                   "[cluster]\nmsr1 ansible_connection=local\nmsa2-client ansible_connection=dropping\n"
                   "[cluster:vars]\nansible_python_interpreter=%s\n" % ansible_python())
        self.play_dir = play_dir
        # the real script, behind a shim that points its host reads at this test's folder
        real = os.path.abspath(os.path.join(ANSIBLE, "files", "stallcap_teardown.py"))
        dpkg = os.path.join(self.top, "dpkg-status")
        self.write(dpkg, "x")
        extra = ["--roots", os.path.join(self.top, "hostroot"), "--sysctl-dir", os.path.join(self.top, "hostroot"), "--dpkg-status", dpkg,
                 "--mounts", os.devnull, "--min-free-gib", "0", "--grace", "5", "--perf-grace", "2"]
        self.write(os.path.join(self.run_dir, "stallcap_teardown.py"),
                   "import os, sys\nos.execv(sys.executable, [sys.executable, '-I', %r] + sys.argv[1:] + %r)\n" % (real, extra))
        subprocess.run([sys.executable, "-I", os.path.join(self.run_dir, "stallcap_teardown.py"), "start", "--run", self.run_dir], check=True, capture_output=True)
        self.procs = []

    def tearDown(self):
        for p in self.procs:
            if p.poll() is None:
                p.kill()
            p.wait()
        shutil.rmtree(self.top, ignore_errors=True)  # the test's own temporary folder

    def write(self, path, text):
        with open(path, "w") as f:
            f.write(text)

    def leftover(self):
        """A column that was cut off: its helper still runs and its raw dump is still there."""
        p = subprocess.Popen([os.path.join(self.run_dir, "stallcap-bin"), "-c", 'trap "exit 0" INT TERM; while :; do sleep 0.05; done', "x", self.cell],
                             executable="/bin/bash")
        self.procs.append(p)
        self.write(os.path.join(self.cell, "stallcap-helper.pid"), "%d\n" % p.pid)
        self.write(os.path.join(self.cell, "stallcap-helper.log"), "STALLCAP ready\n")
        os.makedirs(os.path.join(self.cell, "stallcap-perf"))
        self.write(os.path.join(self.cell, "stallcap-perf", "perf.data.1"), "raw")
        time.sleep(0.4)
        return p

    def play(self, competitor_set="ph2c-x", **extra):
        cmd = ["ansible-playbook", "-i", "inventory.ini", "play.yml", "-e", "bench_target=msr1", "-e", "competitor_set=" + competitor_set,
               "-e", '{"bench_competitors": ["%s"]}' % competitor_set, "-e", "bench_run_dir=" + self.run_dir,
               "-e", "results_local_dir=" + self.results, "-e", "ansible_become=false"]
        for k, v in extra.items():
            cmd += ["-e", "%s=%s" % (k, v)]
        return self.ansible(cmd)

    def ansible(self, cmd):
        env = dict(os.environ, ANSIBLE_CONFIG=os.path.join(self.play_dir, "ansible.cfg"), ANSIBLE_NOCOLOR="1",
                   ANSIBLE_HOME=os.path.join(self.top, "ansible-home"), ANSIBLE_LOCAL_TEMP=os.path.join(self.top, "ansible-tmp"),
                   ANSIBLE_REMOTE_TEMP=os.path.join(self.top, "ansible-remote-tmp"))
        r = subprocess.run(cmd, cwd=self.play_dir, env=env, capture_output=True, text=True, timeout=240)
        return r.returncode, r.stdout + r.stderr

    def workflow_step(self):
        """What the workflow runs when the results hold no check file."""
        return self.ansible(["ansible-playbook", "-i", "inventory.ini", "stallcap-exit.yml", "--limit", "msr1", "-e", "bench_target=msr1",
                             "-e", "results_local_dir=" + self.results, "-e", "bench_root=" + os.path.join(self.top, "bench-root"),
                             "-e", "ansible_become=false"])

    def fetched(self):
        path = os.path.join(self.results, "stallcap-final-check-msr1.txt")
        if not os.path.exists(path):
            return None
        with open(path) as f:
            return f.read()

    def assert_ended(self, out, helper):
        text = self.fetched()
        self.assertIsNotNone(text, "no teardown check reached the results folder:\n" + out)
        self.assertIn("STALLCAP-TEARDOWN scope=run verdict=PASS running=0", text, text)
        self.assertIn("column 00-ph2c-x: no check of its own", text)
        helper.wait(10)
        self.assertFalse(os.path.exists(os.path.join(self.cell, "stallcap-perf", "perf.data.1")), "the raw dump is still there")

    def test_the_loop_finishes(self):
        helper = self.leftover()
        rc, out = self.play()
        self.assertEqual(rc, 0, out)
        self.assert_ended(out, helper)

    def test_a_task_fails_on_the_load_host_and_the_play_aborts(self):
        helper = self.leftover()
        rc, out = self.play(fail_host="msa2-client")
        self.assertNotEqual(rc, 0, out)
        self.assertNotIn('"after"', out.split("stallcap | end the capture")[0], "the play did not abort")
        self.assert_ended(out, helper)

    def test_a_task_fails_on_the_bench_host(self):
        helper = self.leftover()
        rc, out = self.play(fail_host="msr1")
        self.assertNotEqual(rc, 0, out)
        self.assert_ended(out, helper)

    def test_a_host_drops_its_connection_and_the_workflow_step_ends_the_capture(self):
        helper = self.leftover()
        rc, out = self.play(drop_host="msa2-client")
        self.assertNotEqual(rc, 0, out)
        self.assertIn("UNREACHABLE", out)
        # ansible runs no always: for the other host here: this is why the workflow has its own step
        self.assertIsNone(self.fetched(), "ansible now runs the always: after an unreachable host; the note in stallcap_exit.yml is out of date")
        self.assertIsNone(helper.poll())
        rc, out = self.workflow_step()
        self.assertEqual(rc, 0, out)
        self.assert_ended(out, helper)

    def test_a_cancelled_run_the_workflow_step_ends_the_capture(self):
        # a cancelled run: the bench playbook is gone without having run anything of its end
        helper = self.leftover()
        rc, out = self.workflow_step()
        self.assertEqual(rc, 0, out)
        self.assert_ended(out, helper)

    def cleanup_play(self):
        """The two capture tasks of cleanup.yml, cut out verbatim (the rest of that playbook purges hosts and is never run here)."""
        with open(os.path.join(ANSIBLE, "cleanup.yml")) as f:
            text = f.read()
        a = text.index("    # H2CAP stall capture (celeris#1688; throwaway lane): for a run that was cancelled")
        b = text.index("    # ---------- read manifest")
        self.write(os.path.join(self.play_dir, "cleanup-part.yml"), "- hosts: msr1\n  gather_facts: false\n  tasks:\n" + text[a:b])
        return self.ansible(["ansible-playbook", "-i", "inventory.ini", "cleanup-part.yml", "-e", "bench_root=" + os.path.join(self.top, "bench-root"),
                             "-e", "ansible_become=false"])

    def dummy_perf(self, run):
        """A process that ps shows as ".../perf record <run>/..."."""
        cwd = tempfile.mkdtemp(dir=self.top)
        self.write(os.path.join(cwd, "record"), 'trap "" INT TERM; while :; do sleep 0.05; done\n')
        p = subprocess.Popen(["/usr/lib/x/perf", "record", os.path.join(run, "00-c", "stallcap-perf", "perf.data")], executable="/bin/bash", cwd=cwd)
        self.procs.append(p)
        time.sleep(0.4)
        self.assertIsNone(p.poll())
        return p

    def test_cleanup_kills_only_the_noted_run_and_prints_one_check_line(self):
        helper = self.leftover()
        ours = self.dummy_perf(self.run_dir)
        other = self.dummy_perf(os.path.join(self.top, "results-on-host", "run2"))
        rc, out = self.cleanup_play()
        self.assertEqual(rc, 0, out)
        helper.wait(10)
        ours.wait(10)
        self.assertIsNone(other.poll(), "another run's perf was killed")
        lines = [x for x in out.splitlines() if "STALLCAP-CLEANUP" in x]
        self.assertEqual(len(lines), 1, out)
        # the other run's capture is still there, and the line says so
        self.assertIn("verdict=FAIL running=1", lines[0])
        other.kill()
        other.wait()
        rc, out = self.cleanup_play()
        self.assertIn("verdict=PASS running=0 other_perf=0 still_running_after_the_pkills=0", out)

    def test_cleanup_with_no_noted_run_says_so(self):
        os.unlink(os.path.join(self.top, "bench-root", ".stallcap-run-dir"))  # a file of this test
        rc, out = self.cleanup_play()
        self.assertEqual(rc, 0, out)
        self.assertIn("STALLCAP-CLEANUP no stall capture run is recorded on this host", out)

    def test_the_workflow_step_with_no_noted_run_does_nothing(self):
        os.unlink(os.path.join(self.top, "bench-root", ".stallcap-run-dir"))  # a file of this test
        rc, out = self.workflow_step()
        self.assertEqual(rc, 0, out)
        self.assertIn("there is nothing to end", out)
        self.assertIsNone(self.fetched())

    def test_a_run_without_the_capture_does_nothing(self):
        rc, out = self.play(competitor_set="gin-h1", fail_host="msa2-client")
        self.assertNotEqual(rc, 0, out)
        self.assertIsNone(self.fetched())


if __name__ == "__main__":
    unittest.main(verbosity=2)
