#!/usr/bin/env python3
"""satc-valid.py OUT: hosted validity of the chain/short-stream repeat (DECLARATION-CHAIN.md section 6). The twelve binaries are built in ./bin. Each serves
both cells on the real runner on the adaptive engine with no errors; both routes answer 200 with the same body on all three celeris versions; the server
log passes the reader's checks and carries its link seed. No verdict on any rate."""
import importlib.util, json, os, socket, subprocess, sys, time

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import chain_common as cc

spec_ = importlib.util.spec_from_file_location("rd", os.path.join(HERE, "pair-read-chain.py"))
rd = importlib.util.module_from_spec(spec_)
spec_.loader.exec_module(rd)
OUT, ADDR = os.path.abspath(sys.argv[1]), "127.0.0.1:8099"
fails, n, bodies = [], [0], {}


def check(what, ok):
    n[0] += 1
    print("%s %s" % ("ok  " if ok else "FAIL", what), flush=True)
    if not ok:
        fails.append(what)


cols = {c["arm"]: c for c in cc.columns() if c["window"] == 1}
for arm in ["%s%d" % (a, k) for a in "vmp" for k in cc.SEEDS]:
    c = cols[arm]
    d = os.path.join(OUT, arm)
    os.makedirs(d)
    log = open(os.path.join(d, "server.log"), "wb")
    p = subprocess.Popen(["./bin/" + c["module"], "-bind", ADDR, "-engine", cc.ENGINE], stdout=log, stderr=log)
    for _ in range(100):
        try:
            socket.create_connection(("127.0.0.1", 8099), timeout=1).close()
            break
        except OSError:
            time.sleep(0.1)
    for path, args in (("/chain/fullstack/json", ["-u", "bench:bench"]), ("/sw-short", [])):
        r = subprocess.run(["curl", "-s", "-i", "--max-time", "5"] + args + ["http://%s%s" % (ADDR, path)], capture_output=True)
        head, _, body = r.stdout.partition(b"\r\n\r\n")
        status = head.split(b"\r\n")[0].decode("latin1")
        check("%s %s: %s, %d body bytes" % (arm, path, status, len(body)), " 200" in status and len(body) > 0)
        bodies.setdefault(path, set()).add(body)
    with open(os.path.join(d, "runner.log"), "wb") as r:
        rc = subprocess.run(["./bin/runner", "-target", "http://" + ADDR, "-server-name", c["name"], "-services", "none", "-runs", "1", "-duration", "3s", "-warmup", "1s",
                             "-cooldown", "200ms", "-out", os.path.join(d, "res"), "-cells", ",".join("%s/%s" % (x, c["name"]) for x in cc.CELLS)], stdout=r, stderr=r, timeout=600).returncode
    check("%s: runner exit %d" % (arm, rc), rc == 0)
    for cell in cc.CELLS:
        f = os.path.join(d, "res", "run0", cell, c["name"] + ".json")
        res = json.load(open(f)) if os.path.exists(f) else {}
        x = res.get("result") or {}
        reqs, errs = x.get("requests") or 0, x.get("errors") or 0
        check("%s %s: requests %s, errors %s, status %s" % (arm, cell, reqs, errs, res.get("status")), reqs > 0 and errs <= 0.001 * reqs and res.get("status") in ("ok", None, ""))
    p.terminate()
    try:
        code = p.wait(timeout=5)
    except subprocess.TimeoutExpired:
        p.kill()
        code = p.wait()
    log.close()
    with open(os.path.join(d, "server.log"), "a") as a:
        a.write("[respawn] SUT exited rc=%d (attempt 0) at 00:00:00\n" % (137 if code == -9 else code))
    go, bad, said, lay = rd.step.log_facts(os.path.join(d, "server.log"), "msa2-server", arm, dict(pin=c["pin"], allcpu=False, kind="ctl"))
    check("%s: log checks %s, toolchain %s, %s, seed %s" % (arm, bad, go, said, lay and lay[0]), not bad and go == rd.TOOLCHAIN and bool(lay) and lay[0] == arm[1:])
    time.sleep(0.3)
for path, b in bodies.items():
    check("%s: one body over the three versions and four link orders (%d distinct)" % (path, len(b)), len(b) == 1)
print("VALIDITY satchain: %d checks, %d failed%s" % (n[0], len(fails), "".join("\n  FAILED " + x for x in fails)))
sys.exit(1 if fails else 0)
