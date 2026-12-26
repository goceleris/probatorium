#!/usr/bin/env python3
"""redischk.py: does GET /cache-pipeline?n=10 do the same work on v1.5.11 and main 4772004e? (The two server modules of SATWamd64-ad, adaptive engine, a real
Redis.) Per arm, after CONFIG RESETSTAT: 500 requests on one connection, then 128 connections x 200 requests. Redis's own counters are divided by the number
of requests. Pass when, on both arms and both loads: every response is 200, one and the same body; cmdstat_get is exactly 10 per request with no failed or
rejected call. Bytes, reads and writes per request and one request's MONITOR lines are printed."""
import http.client, os, re, socket, subprocess, sys, threading, time

PORT, RPORT = 8099, 6379


def redis_cmd(line):
    s = socket.create_connection(("127.0.0.1", RPORT), timeout=10)
    s.sendall(line.encode() + b"\r\n")
    f = s.makefile("rb")
    first = f.readline()
    if first[:1] == b"$":
        n = int(first[1:])
        data = f.read(n + 2)[:n].decode()
    else:
        data = first.decode().strip()
    s.close()
    return data


def info(section):
    return dict(l.split(":", 1) for l in redis_cmd("INFO " + section).splitlines() if ":" in l)


def load(conns, each):
    bodies, codes, lock = set(), {}, threading.Lock()

    def worker():
        c = http.client.HTTPConnection("127.0.0.1", PORT, timeout=30)
        for _ in range(each):
            c.request("GET", "/cache-pipeline?n=10")
            r = c.getresponse()
            b = r.read()
            with lock:
                bodies.add(b)
                codes[r.status] = codes.get(r.status, 0) + 1
        c.close()

    t = [threading.Thread(target=worker) for _ in range(conns)]
    t0 = time.time()
    for x in t:
        x.start()
    for x in t:
        x.join()
    return bodies, codes, time.time() - t0


def counters():
    st, cm = info("stats"), info("commandstats")
    get = dict(kv.split("=") for kv in cm.get("cmdstat_get", "calls=0,failed_calls=0,rejected_calls=0").split(","))
    out = {k: int(st.get(k, 0)) for k in ("total_commands_processed", "total_net_input_bytes", "total_net_output_bytes", "total_reads_processed", "total_writes_processed", "total_connections_received")}
    out.update(get_calls=int(get["calls"]), get_failed=int(get.get("failed_calls", 0)), get_rejected=int(get.get("rejected_calls", 0)))
    out["commands_seen"] = sorted(cm)
    return out


fails, all_bodies = [], set()
def proc(pid):
    """server threads now, and CPU seconds used so far"""
    th = [l.split()[1] for l in open("/proc/%d/status" % pid) if l.startswith("Threads:")][0]
    f = open("/proc/%d/stat" % pid).read().rsplit(")", 1)[1].split()
    return int(th), (int(f[11]) + int(f[12])) / os.sysconf("SC_CLK_TCK")


for arm, binary, extra in (("v1.5.11", "celeris_swv1511", {}), ("main 4772004e", "celeris_satwm", {}),
                           ("main 4772004e, DIRECT_WAIT=netpoll", "celeris_satwm", {"CELERIS_REDIS_DIRECT_WAIT": "netpoll"})):
    log = open("/tmp/%s.log" % binary, "wb")
    p = subprocess.Popen(["./bin/" + binary, "-bind", "127.0.0.1:%d" % PORT, "-engine", "adaptive-auto+upg-async"], stdout=log, stderr=log, env=dict(os.environ, **extra))
    for _ in range(100):
        try:
            socket.create_connection(("127.0.0.1", PORT), timeout=1).close()
            break
        except OSError:
            time.sleep(0.1)
    load(16, 20)  # open the pool before counting
    mon = socket.create_connection(("127.0.0.1", RPORT), timeout=5)
    mon.sendall(b"MONITOR\r\n")
    mon.recv(100)
    load(1, 1)
    time.sleep(0.3)
    lines = mon.recv(65536).decode(errors="replace").strip().splitlines()
    mon.close()
    print("== %s: one request's commands as Redis saw them (%d): %s" % (arm, len(lines), [re.sub(r"^\+[\d.]+ \[\d+ [\d.:]+\] ", "", l) for l in lines]))
    for label, conns, each in (("1 connection", 1, 500), ("128 connections", 128, 200)):
        time.sleep(0.5)
        redis_cmd("CONFIG RESETSTAT")
        cpu0 = proc(p.pid)[1]
        bodies, codes, secs = load(conns, each)
        threads, cpu1 = proc(p.pid)
        time.sleep(0.5)
        c = counters()
        n = conns * each
        all_bodies |= bodies
        print("%s, %s: %d requests in %.1f s, status %s, bodies %s" % (arm, label, n, secs, codes, sorted(bodies)))
        print("   per request: GET calls %.4f (failed %d, rejected %d), bytes into Redis %.1f, bytes out of Redis %.1f, Redis reads %.3f, writes %.3f; new connections %d; command kinds %s" % (
            c["get_calls"] / n, c["get_failed"], c["get_rejected"], c["total_net_input_bytes"] / n, c["total_net_output_bytes"] / n, c["total_reads_processed"] / n,
            c["total_writes_processed"] / n, c["total_connections_received"], c["commands_seen"]))
        print("   server: %d threads after the load, %.2f CPU s, %.0f req/s (hosted: indicative only)" % (threads, cpu1 - cpu0, n / secs))
        if codes != {200: n} or len(bodies) != 1 or c["get_calls"] != 10 * n or c["get_failed"] or c["get_rejected"]:
            fails.append("%s, %s" % (arm, label))
    p.kill()
    p.wait()
if len(all_bodies) != 1:
    fails.append("bodies differ between arms: %s" % sorted(all_bodies))
print("REDISCHK: %s" % ("SAME WORK: 10 GETs and one same body per request on every arm" if not fails else "DIFFERENT or FAILED: %s" % fails))
sys.exit(1 if fails else 0)
