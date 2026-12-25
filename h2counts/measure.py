#!/usr/bin/env python3
"""Instructions and allocations per response of Context.Blob at 0, 1, 3 and 8
handler headers, HTTP/2 and HTTP/1.1, for two builds of one celeris revision
(throwaway branch).

Arm A: celeris c3ac63df. Arm B: the same with final.patch applied (the two
files of the native HTTP/2 writers; Context.Blob is the same source in both).
Instructions: valgrind callgrind, self counts per function, one server process
per arm instance. Allocations: runtime.MemStats of a server run without
valgrind. Both arms have the two adaptive-promotion time limits in handler.go
raised to one hour (under valgrind every handler looks slow and the route would
move to the dispatch goroutine); nothing else differs from the revision.
"""
import json
import os
import re
import signal
import socket
import statistics
import subprocess
import sys
import threading
import time

HERE = os.path.dirname(os.path.abspath(__file__))
WORK = os.environ.get("WORK", "/tmp/h2counts")
OUT = os.path.join(WORK, "out")
BASE = "c3ac63dfa54a453fc1cd06cfb34e21006a4320c3"
ARMS = ("A", "B")
INSTANCES = ("A", "B", "A", "B")
# (case name, protocol, path): handler headers are the digit in the path
CASES = ([("h2 inline %s %d" % (t, n), "h2", "/%s%d" % (p, n)) for t, p, ns in
          (("text/plain", "b", (0, 1, 3, 8)), ("text/html", "h", (0,))) for n in ns]
         + [("h2 pool %s %d" % (t, n), "h2", "/%s%d" % (p, n)) for t, p, ns in
            (("text/plain", "ab", (0, 1, 3, 8)), ("text/html", "ah", (0,))) for n in ns]
         + [("h1 inline %s %d" % (t, n), "h1", "/%s%d" % (p, n)) for t, p, ns in
            (("text/plain", "b", (0, 1, 3, 8)), ("text/html", "h", (0,))) for n in ns])
REPS = 3
N_CG, N_ALLOC, CONNS, WARMUP = 6000, 40000, 8, 1000
PORT = 18080


def log(s):
    print(s, flush=True)


def sh(cmd, **kw):
    r = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, **kw)
    if r.returncode != 0:
        raise RuntimeError("%s -> %d\n%s" % (" ".join(cmd), r.returncode, r.stdout[-4000:]))
    return r.stdout


def build():
    os.makedirs(os.path.join(WORK, "bin"), exist_ok=True)
    os.makedirs(OUT, exist_ok=True)
    wt = os.path.join(WORK, "celeris-wt")
    sh(["git", "clone", "-q", "https://github.com/goceleris/celeris.git", wt])
    for d in ("server", "load"):
        sh(["cp", "-r", os.path.join(HERE, d), os.path.join(WORK, d)])
    with open(os.path.join(WORK, "load", "go.mod"), "w") as f:
        f.write("module h2counts/load\n\ngo 1.27.4\n")
    sh(["go", "build", "-o", os.path.join(WORK, "bin", "load"), "."], cwd=os.path.join(WORK, "load"))
    srv = os.path.join(WORK, "server")
    with open(os.path.join(srv, "go.mod"), "w") as f:
        f.write("module h2counts/server\n\ngo 1.27.4\n\nrequire github.com/goceleris/celeris v0.0.0\n\n"
                "replace github.com/goceleris/celeris => ../celeris-wt\n")
    for arm in ARMS:
        sh(["git", "-C", wt, "checkout", "-qf", "--detach", BASE])
        if arm == "B":
            sh(["git", "-C", wt, "apply", os.path.join(HERE, "final.patch")])
        hp = os.path.join(wt, "handler.go")
        with open(hp) as f:
            src = f.read()
        src, n = re.subn(r"(?m)^const (adaptivePromoteThreshold|adaptiveBlockingThreshold) = .*$",
                         r"const \1 = time.Hour", src)
        if n != 2:
            raise RuntimeError("expected two time limits, raised %d" % n)
        with open(hp, "w") as f:
            f.write(src)
        sh(["go", "mod", "tidy"], cwd=srv)
        sh(["go", "build", "-trimpath", "-buildvcs=false", "-o", os.path.join(WORK, "bin", arm), "."], cwd=srv)
        log("ARM %s built from %s, changed files:\n%s" % (arm, BASE[:8], sh(["git", "-C", wt, "diff", "--stat"]).rstrip()))


class Server:
    def __init__(self, arm, wrapper=()):
        env = dict(os.environ)
        if wrapper:
            env["GODEBUG"] = "asyncpreemptoff=1"
        self.lines = []
        self.p = subprocess.Popen(list(wrapper) + [os.path.join(WORK, "bin", arm), "-bind", "127.0.0.1:%d" % PORT],
                                  stderr=subprocess.PIPE, stdout=subprocess.DEVNULL, text=True, env=env)
        threading.Thread(target=self._read, daemon=True).start()
        end = time.time() + 90
        while True:
            if self.p.poll() is not None:
                raise RuntimeError("server exited: " + "".join(self.lines[-30:]))
            try:
                socket.create_connection(("127.0.0.1", PORT), 1).close()
                break
            except OSError:
                if time.time() > end:
                    self.stop()
                    raise RuntimeError("server not listening: " + "".join(self.lines[-30:]))
                time.sleep(0.1)
        time.sleep(0.5)

    def _read(self):
        for l in self.p.stderr:
            self.lines.append(l)

    def memstats(self):
        n = len([l for l in self.lines if l.startswith("MEMSTATS")])
        os.kill(self.p.pid, signal.SIGUSR1)
        end = time.time() + 30
        while True:
            m = [l for l in self.lines if l.startswith("MEMSTATS")]
            if len(m) > n:
                return {k: int(v) for k, v in re.findall(r"(\w+)=(\d+)", m[-1])}
            if time.time() > end:
                raise RuntimeError("no MEMSTATS")
            time.sleep(0.02)

    def stop(self):
        if self.p.poll() is None:
            self.p.terminate()
            try:
                self.p.wait(30)
            except subprocess.TimeoutExpired:
                self.p.kill()
                self.p.wait()


class Client:
    def __init__(self, proto, path, n):
        self.p = subprocess.Popen(
            [os.path.join(WORK, "bin", "load"), "-addr", "127.0.0.1:%d" % PORT, "-proto", proto, "-path", path,
             "-conns", str(CONNS), "-warmup", str(WARMUP), "-n", str(n)],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
        self.timer = threading.Timer(300, self.p.kill)
        self.timer.daemon = True
        self.timer.start()
        self.sample = self._until("SAMPLE")[7:].strip()
        self._until("READY")

    def _until(self, word):
        seen = []
        for l in self.p.stdout:
            if l.startswith(word):
                return l
            seen.append(l)
        raise RuntimeError("client ended before %s: %s" % (word, "".join(seen)[-2000:]))

    def go(self):
        self.p.stdin.write("go\n")
        self.p.stdin.flush()
        return {k: int(v) for k, v in re.findall(r"(\w+)=(\d+)", self._until("DONE"))}

    def close(self):
        try:
            self.p.stdin.write("bye\n")
            self.p.stdin.flush()
            self.p.wait(60)
        finally:
            self.timer.cancel()


def parse_callgrind(path):
    """Self instructions per function."""
    names, fn_self, cur, skip = {}, {}, None, False

    def name_of(spec):
        m = re.match(r"\((\d+)\)(?: (.*))?$", spec)
        if not m:
            return spec
        if m.group(2) is not None:
            names[m.group(1)] = m.group(2)
        return names.get(m.group(1), "?" + m.group(1))

    with open(path, errors="replace") as f:
        for line in f:
            line = line.rstrip("\n")
            if not line:
                continue
            c = line[0]
            if c.isdigit() or c in "+-*":
                if skip:
                    skip = False
                    continue
                p = line.split()
                if len(p) > 1:
                    fn_self[cur] = fn_self.get(cur, 0) + int(p[1])
            elif line.startswith("fn="):
                cur = name_of(line[3:])
            elif line.startswith("cfn="):
                name_of(line[4:])
            elif line.startswith("calls="):
                skip = True
    out = {}
    for k, v in fn_self.items():
        k = re.sub(r"'\d+$", "", k)  # callgrind numbers recursion contexts
        out[k] = out.get(k, 0) + v
    return out


def category(fn):
    if fn.startswith("github.com/goceleris/celeris"):
        return "celeris"
    if fn.startswith("main."):
        return "app"
    if fn.startswith(("runtime.", "runtime/", "internal/runtime", "gcWriteBarrier")) or fn in (
            "memeqbody", "indexbytebody", "cmpbody", "memeqbody<>", "aeshashbody", "countbody"):
        return "runtime"
    return "other"


def cg_cells(arm, instance):
    out_base = os.path.join(WORK, "cg.%s%d" % (arm, instance))
    srv = Server(arm, wrapper=("valgrind", "--tool=callgrind", "--quiet", "--fair-sched=yes",
                               "--callgrind-out-file=" + out_base, "--log-file=" + out_base + ".valgrind"))
    cells, seq = {}, 0
    try:
        for case, proto, path_ in CASES:
                reps = []
                for _ in range(REPS):
                    seq += 1
                    c = Client(proto, path_, N_CG)
                    sh(["callgrind_control", "-z", str(srv.p.pid)])
                    r = c.go()
                    sh(["callgrind_control", "-d", str(srv.p.pid)])
                    path = "%s.%d" % (out_base, seq)
                    end = time.time() + 60
                    while not os.path.exists(path) or "totals:" not in open(path, errors="replace").read()[-200:]:
                        if time.time() > end:
                            raise RuntimeError("no callgrind dump " + path)
                        time.sleep(0.1)
                    c.close()
                    fn = parse_callgrind(path)
                    os.remove(path)
                    n = r["reqs"]
                    cats = {"celeris": 0, "app": 0, "runtime": 0, "other": 0}
                    for k, v in fn.items():
                        cats[category(k)] += v / n
                    reps.append({"instr": sum(fn.values()) / n,
                                 "nonrt": cats["celeris"] + cats["app"] + cats["other"],
                                 "celeris": cats["celeris"], "app": cats["app"], "runtime": cats["runtime"],
                                 "other": cats["other"], "resp_bytes": r["bytes"] / n, "sample": c.sample,
                                 "fn": {k: round(v / n, 3) for k, v in fn.items() if v / n >= 0.05}})
                cells[case] = reps
                x = reps[0]
                writers = sorted(f.rsplit("/", 1)[-1] for f in x["fn"] if f.endswith(".WriteResponse"))
                log("CG %s#%d %s nonrt=%s blob=%.1f writer=%.1f %s | %s" % (
                    arm, instance, case, med(reps, "nonrt"), statistics.median([blob(r["fn"]) for r in reps]),
                    statistics.median([writer(r["fn"]) for r in reps]), writers, x["sample"][:160]))
    finally:
        srv.stop()
    return cells


def blob(fn):
    """Instructions in Context.Blob."""
    return sum(v for k, v in fn.items() if k.endswith("celeris.(*Context).Blob"))


def writer(fn):
    """Instructions in the response writer and the de-duplication it calls:
    WriteResponse (all of them), oneFraming and framingName where they are not
    inlined, NamesTwice, OneOfEach and strings.EqualFold."""
    return sum(v for k, v in fn.items() if re.search(
        r"\.WriteResponse$|internal/conn\.(oneFraming|framingName)$|stream\.NamesTwice|stream\.OneOfEach|^strings\.EqualFold", k))


def med(reps, key):
    v = [r[key] for r in reps]
    return "%.1f[%.1f..%.1f]" % (statistics.median(v), min(v), max(v))


def alloc_cells(arm):
    srv = Server(arm)
    cells = {}
    try:
        for case, proto, path_ in CASES:
                reps = []
                for _ in range(REPS):
                    c = Client(proto, path_, N_ALLOC)
                    m0 = srv.memstats()
                    r = c.go()
                    m1 = srv.memstats()
                    c.close()
                    reps.append({"allocs": (m1["mallocs"] - m0["mallocs"]) / r["reqs"],
                                 "alloc_bytes": (m1["totalalloc"] - m0["totalalloc"]) / r["reqs"],
                                 "resp_bytes": r["bytes"] / r["reqs"], "sample": c.sample})
                cells[case] = reps
                log("ALLOC %s %s allocs=%s bytes=%s response=%.1f" % (
                    arm, case, med(reps, "allocs"), med(reps, "alloc_bytes"), reps[0]["resp_bytes"]))
    finally:
        srv.stop()
    return cells


def main():
    build()
    log("HOST machine=%s cpus=%d kernel=%s" % (os.uname().machine, os.cpu_count(), os.uname().release))
    log(sh(["sh", "-c", "lscpu | grep -E 'Model name' ; go version; valgrind --version"]))
    res = {"machine": os.uname().machine, "cg": [], "alloc": {}}

    def save():
        with open(os.path.join(OUT, "h2counts-%s.json" % os.uname().machine), "w") as f:
            json.dump(res, f)

    for arm in ARMS:
        res["alloc"][arm] = alloc_cells(arm)
        save()
    for i, arm in enumerate(INSTANCES):
        res["cg"].append({"arm": arm, "instance": i, "cells": cg_cells(arm, i)})
        save()

    log("\nPER RESPONSE, B minus A (callgrind, median of all repeats)")
    for case, _, _ in CASES:
        reps = {a: [r for inst in res["cg"] if inst["arm"] == a for r in inst["cells"][case]] for a in ARMS}

        def diff(f):
            return statistics.median([f(r) for r in reps["B"]]) - statistics.median([f(r) for r in reps["A"]])

        al = {m: statistics.median([r[m] for r in res["alloc"]["B"][case]])
              - statistics.median([r[m] for r in res["alloc"]["A"][case]]) for m in ("allocs", "alloc_bytes")}
        log("DELTA %s blob=%+.1f writer=%+.1f celeris=%+.1f nonrt=%+.1f allocs=%+.3f bytes=%+.2f" % (
            case, diff(lambda r: blob(r["fn"])), diff(lambda r: writer(r["fn"])), diff(lambda r: r["celeris"]),
            diff(lambda r: r["nonrt"]), al["allocs"], al["alloc_bytes"]))


if __name__ == "__main__":
    sys.exit(main())
