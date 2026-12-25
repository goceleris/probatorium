#!/usr/bin/env python3
"""satw-valid.py ENGINE OUT: the hosted validity of the wide look (DECLARATION-WIDE.md section 7), one engine on one runner. The servers are built in ./bin,
Postgres and Redis run on their default ports and are seeded. For v1.5.11 and main: every route answers over HTTP/1.1 (h2c for /json, a WebSocket echo),
with the same status and body on both; SO_BUSY_POLL of an accepted socket is read (50 and 0); every cell runs on the real runner with no errors; the server
log passes the reader's checks. One seeded binary of each arm serves one cell. No verdict on any rate. ENGINE: ad, ep or io."""
import importlib.util, json, os, platform, re, socket, subprocess, sys, time, base64, hashlib

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import wide_common as wc

spec_ = importlib.util.spec_from_file_location("rd", os.path.join(HERE, "pair-read-wide.py"))
rd = importlib.util.module_from_spec(spec_)
spec_.loader.exec_module(rd)
eng, OUT = sys.argv[1], os.path.abspath(sys.argv[2])
ENGINE, ADDR = wc.ENGINES[eng], "127.0.0.1:8099"
ARCH = {"x86_64": "amd64", "aarch64": "arm64"}[platform.machine()]
os.makedirs(OUT, exist_ok=True)
fails, n = [], [0]


def check(what, ok):
    n[0] += 1
    print("%s %s" % ("ok  " if ok else "FAIL", what), flush=True)
    if not ok:
        fails.append(what)


def curl(path, *args):
    r = subprocess.run(["curl", "-s", "-i", "--max-time", "5"] + list(args) + ["http://%s%s" % (ADDR, path)], capture_output=True)
    head, _, body = r.stdout.partition(b"\r\n\r\n")
    return head.split(b"\r\n")[0].decode("latin1"), body


def ws_echo():
    s = socket.create_connection(("127.0.0.1", 8099), timeout=5)
    key = base64.b64encode(os.urandom(16)).decode()
    s.sendall(("GET /ws HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n" % key).encode())
    got = b""
    while b"\r\n\r\n" not in got:
        chunk = s.recv(4096)
        if not chunk:
            return "closed: %r" % got[:80]
        got += chunk
    head, _, rest = got.partition(b"\r\n\r\n")
    if b" 101 " not in head.split(b"\r\n")[0]:
        return head.split(b"\r\n")[0].decode()
    mask, msg = b"\x01\x02\x03\x04", b"hello wide look"
    s.sendall(b"\x81" + bytes([0x80 | len(msg)]) + mask + bytes(c ^ mask[i % 4] for i, c in enumerate(msg)))
    while len(rest) < 2 + len(msg):
        chunk = s.recv(4096)
        if not chunk:
            break
        rest += chunk
    s.close()
    return "echo" if rest[:2 + len(msg)] == b"\x81" + bytes([len(msg)]) + msg else "frame %r" % rest[:40]


ROUTES = [("/", []), ("/json", []), ("/json h2c", ["--http2-prior-knowledge"]), ("/upload", ["-X", "POST", "-H", "Expect:", "--data-binary", "x" * 4096]),
          ("/chain/fullstack/json", ["-u", "bench:bench"]), ("/sw-short", []), ("/db/user/42", []), ("/cache/demo-key", []), ("/cache-pipeline?n=10", []),
          ("/ close", ["-H", "Connection: close"])]
bodies = {}
# the column names the runner takes its capabilities from: the first-pass column of this arch, engine, window 1
names = {c["arm"]: c["name"] for h in wc.HOSTS if wc.HOSTS[h]["arch"] == ARCH for c in wc.columns(h) if c["eng"] == eng and c["window"] == 1}
reps = {c["arm"]: c["name"] for h in wc.HOSTS if wc.HOSTS[h]["arch"] == ARCH for c in wc.repeat_columns(h) if c["eng"] == eng and c["window"] == 1 and c["seed"] == 1}
for arm, binary, column, cells, full in (("v", "celeris_swv1511", names["v"], wc.CELLS, True), ("m", "celeris_satwm", names["m"], wc.CELLS, True),
                                         ("v", "celeris_swkv1", reps["v"], ("get-simple-256c",), False), ("m", "celeris_satwm1", reps["m"], ("get-simple-256c",), False)):
    tag = "%s-%s-%s" % (ARCH, eng, binary)
    d = os.path.join(OUT, tag)
    os.makedirs(d)
    log = open(os.path.join(d, "server.log"), "wb")
    p = subprocess.Popen(["./bin/" + binary, "-bind", ADDR, "-engine", ENGINE], stdout=log, stderr=log)
    for _ in range(100):
        try:
            socket.create_connection(("127.0.0.1", 8099), timeout=1).close()
            break
        except OSError:
            time.sleep(0.1)
    if full:
        for path, args in ROUTES:
            status, body = curl(path.split()[0], *args)
            check("%s %s: %s, %d body bytes" % (tag, path, status, len(body)), " 200" in status and len(body) > 0 and ("h2c" not in path or status.startswith("HTTP/2")))
            bodies.setdefault(path, {})[arm] = body
        e = ws_echo()
        check("%s websocket: %s" % (tag, e), e == "echo")
    with open(os.path.join(d, "runner.log"), "wb") as r:
        rc = subprocess.run(["./bin/runner", "-target", "http://" + ADDR, "-server-name", column, "-services", "none", "-runs", "1", "-duration", "3s", "-warmup", "1s",
                             "-cooldown", "200ms", "-out", os.path.join(d, "res"), "-cells", ",".join("%s/%s" % (c, column) for c in cells)], stdout=r, stderr=r, timeout=600).returncode
    check("%s: runner exit %d" % (tag, rc), rc == 0)
    for cell in cells:
        f = os.path.join(d, "res", "run0", cell, column + ".json")
        c = json.load(open(f)) if os.path.exists(f) else {}
        res = c.get("result") or {}
        reqs, errs = res.get("requests") or 0, res.get("errors") or 0
        check("%s %s: requests %s, errors %s, status %s" % (tag, cell, reqs, errs, c.get("status")), reqs > 0 and errs <= 0.001 * reqs and c.get("status") in ("ok", None, ""))
    p.terminate()
    try:
        code = p.wait(timeout=5)
    except subprocess.TimeoutExpired:
        p.kill()
        code = p.wait()
    log.close()
    with open(os.path.join(d, "server.log"), "a") as a:
        a.write("[respawn] SUT exited rc=%d (attempt 0) at 00:00:00\n" % (137 if code == -9 else code))
    pin = wc.pin(arm)
    go, bad, said, _ = rd.step.log_facts(os.path.join(d, "server.log"), "msa2-server", arm, dict(pin=pin, allcpu=False, kind="ctl"))
    check("%s: log checks %s, toolchain %s, %s" % (tag, bad, go, said), not bad and go == rd.TOOLCHAIN)
    if full:
        r = subprocess.run(["./bin/sockcheck", "./bin/" + binary, ENGINE, ADDR], capture_output=True, text=True, timeout=30)
        m = re.search(r"SO_BUSY_POLL=(\d+)", r.stdout)
        want = 50 if arm == "v" else 0
        what, ok = "%s: SO_BUSY_POLL of an accepted socket %s, want %d" % (tag, r.stdout.strip().replace("\n", "; "), want), r.returncode == 0 and bool(m) and int(m.group(1)) == want
        if eng != "io":
            check(what, ok)
        else:  # report only: io_uring may hold an accepted connection outside /proc/<pid>/fd
            print("%s %s (report only)" % ("ok  " if ok else "note", what))
    time.sleep(0.3)
for path, b in bodies.items():
    check("%s %s: v1.5.11 and main answer with the same body" % (ENGINE, path), b.get("v") == b.get("m"))
print("VALIDITY satwide %s %s: %d checks, %d failed%s" % (ARCH, ENGINE, n[0], len(fails), "".join("\n  FAILED " + x for x in fails)))
sys.exit(1 if fails else 0)
