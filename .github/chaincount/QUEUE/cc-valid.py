#!/usr/bin/env python3
"""cc-valid.py OUT: hosted validity of the rate-limit-key run (DECLARATION-CC.md section 6), the eight binaries in ./bin, both engine values of each.
(1) Same response: status, header names and values in order (date, x-request-id and x-ratelimit-remaining/reset masked) and body of one chain request are one
and the same on every binary and arm. (2) The key is what the arm says, by behaviour: with CC_VALIDITY_BURST=5, a first connection gets 5 of 6 requests; a
second connection then gets 5 (a bucket per connection) or 0 (one bucket for the peer IP). (3) The cell on the real runner, errors within 0.1 %, and the
reader's log checks. No verdict on any rate."""
import http.client, importlib.util, json, os, socket, subprocess, sys, time

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import cc_common as cc

spec_ = importlib.util.spec_from_file_location("rd", os.path.join(HERE, "pair-read-cc.py"))
rd = importlib.util.module_from_spec(spec_)
spec_.loader.exec_module(rd)
OUT, ADDR, PATH = os.path.abspath(sys.argv[1]), "127.0.0.1:8099", "/chain/fullstack/json"
AUTH = {"Authorization": "Basic YmVuY2g6YmVuY2g=", "Connection": "keep-alive"}
SHARES = {"v": False, "w": False, "m": True, "k": False}  # does a second connection share the first one's bucket
MASK = ("date", "x-request-id", "x-ratelimit-remaining", "x-ratelimit-reset")
fails, n, answers = [], [0], {}


def check(what, ok):
    n[0] += 1
    print("%s %s" % ("ok  " if ok else "FAIL", what), flush=True)
    if not ok:
        fails.append(what)


def start(c, log, env):
    p = subprocess.Popen(["./bin/" + c["module"], "-bind", ADDR, "-engine", c["arg"]], stdout=log, stderr=log, env=dict(os.environ, **env))
    for _ in range(100):
        try:
            socket.create_connection(("127.0.0.1", 8099), timeout=1).close()
            break
        except OSError:
            time.sleep(0.1)
    return p


def stop(p):
    p.terminate()
    try:
        return p.wait(timeout=5)
    except subprocess.TimeoutExpired:
        p.kill()
        return p.wait()


def ask(conn):
    conn.request("GET", PATH, headers=AUTH)
    r = conn.getresponse()
    body = r.read()
    return r.status, r.getheaders(), body


cols = {c["arm"]: c for c in cc.columns() if c["window"] == 1}
for arm in ["%s%d" % (x, k) for k in cc.SEEDS for x in cc.ARMS]:
    c, x = cols[arm], cc.letter(arm)
    d = os.path.join(OUT, arm)
    os.makedirs(d)
    with open(os.path.join(d, "burst.log"), "wb") as log:
        p = start(c, log, {"CC_VALIDITY_BURST": "5"})
        a, b = http.client.HTTPConnection("127.0.0.1", 8099, timeout=10), http.client.HTTPConnection("127.0.0.1", 8099, timeout=10)
        first = [ask(a)[0] for _ in range(6)]
        second = [ask(b)[0] for _ in range(6)]
        a.close()
        b.close()
        stop(p)
    ok2 = second.count(200) == (0 if SHARES[x] else 5)
    check("%s (%s): first connection %d of 6 pass, second %d of 6: %s" % (arm, c["arg"], first.count(200), second.count(200),
          "one bucket for the peer IP" if second.count(200) == 0 else "a bucket per connection"), first.count(200) == 5 and ok2)
    log = open(os.path.join(d, "server.log"), "wb")
    p = start(c, log, {})
    h = http.client.HTTPConnection("127.0.0.1", 8099, timeout=10)
    status, headers, body = ask(h)
    h.close()
    masked = (status, tuple((k.lower(), "*" if k.lower() in MASK else v) for k, v in headers), body)
    answers.setdefault(masked, []).append(arm)
    with open(os.path.join(d, "runner.log"), "wb") as r:
        rc = subprocess.run(["./bin/runner", "-target", "http://" + ADDR, "-server-name", c["name"], "-services", "none", "-runs", "1", "-duration", "3s", "-warmup", "1s",
                             "-cooldown", "200ms", "-out", os.path.join(d, "res"), "-cells", "%s/%s" % (cc.CELL, c["name"])], stdout=r, stderr=r, timeout=600).returncode
    f = os.path.join(d, "res", "run0", cc.CELL, c["name"] + ".json")
    res = json.load(open(f)) if os.path.exists(f) else {}
    y = res.get("result") or {}
    reqs, errs = y.get("requests") or 0, y.get("errors") or 0
    check("%s cell: runner exit %d, requests %s, errors %s, status %s" % (arm, rc, reqs, errs, res.get("status")), rc == 0 and reqs > 0 and errs <= 0.001 * reqs and res.get("status") in ("ok", None, ""))
    code = stop(p)
    log.close()
    with open(os.path.join(d, "server.log"), "a") as out:
        out.write("[respawn] SUT exited rc=%d (attempt 0) at 00:00:00\n" % (137 if code == -9 else code))
    go, bad, said, lay = rd.step.log_facts(os.path.join(d, "server.log"), "msa2-server", arm, dict(pin=c["pin"], allcpu=False, kind="ctl"))
    keys = rd.KEYLINE.findall(open(os.path.join(d, "server.log"), errors="replace").read())
    check("%s: log checks %s, toolchain %s, seed %s, %s" % (arm, bad, go, lay and lay[0], keys),
          not bad and go == rd.TOOLCHAIN and bool(lay) and lay[0] == str(cc.seed(arm)) and keys == [(c["arg"], cc.KEY[x], "1000000")])
    time.sleep(0.3)
for i, (m, arms) in enumerate(answers.items()):
    print("answer %d: status %d, %d headers %s, body %r, arms %s" % (i + 1, m[0], len(m[1]), [k for k, _ in m[1]], m[2], arms))
check("one and the same response on all 16 binary x arm (%d distinct)" % len(answers), len(answers) == 1 and next(iter(answers))[0] == 200)
print("VALIDITY chaincount: %d checks, %d failed%s" % (n[0], len(fails), "".join("\n  FAILED " + x for x in fails)))
sys.exit(1 if fails else 0)
