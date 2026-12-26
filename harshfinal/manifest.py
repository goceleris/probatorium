#!/usr/bin/env python3
"""MANIFEST-CLUSTER.sha256: generate it, verify it, and check the copy of F against the laptop's own manifest.

  manifest.py generate [--root DIR]            write harshfinal/MANIFEST-CLUSTER.sha256 (sha256 of every shipped file, sorted, paths relative to the repository root)
  manifest.py verify   [--root DIR] [--expect-sha HEX]
                                               1. the sha256 of MANIFEST-CLUSTER.sha256 equals HEX (when given);
                                               2. every line of it matches its file, and no file of harshfinal/ or of the workflow pair is missing from it;
                                               3. every line of the laptop manifest (harshfinal/F/MANIFEST.sha256) is accounted for: the file is
                                                  byte-identical, or it is one of the eight declared substitutions (F-SUBSTITUTED.txt: frozen hash must be the manifest's line,
                                                  shipped hash must be the file's), or it is declared not shipped (F-NOT-SHIPPED.txt: exactly the freeze-check records);
                                               4. every file under harshfinal/F is either in the laptop manifest or is the manifest itself.
  manifest.py --selftest

Exit 0 = all consistent. Prints one line per problem and a summary.
The shipped set: everything under harshfinal/ except MANIFEST-CLUSTER.sha256 itself, plus the two workflow files (the hash of the manifest is the workflow
input manifest_sha256 and is given in the pull request, never written into a file the manifest lists)."""
import hashlib, os, sys, tempfile

EXTRA = [".github/workflows/harsh-matrix-final.yml", ".github/workflows/harsh-matrix-final-cluster.yml"]
MAN = "harshfinal/MANIFEST-CLUSTER.sha256"


def sha(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


def shipped(root):
    out = []
    for d, dirs, files in os.walk(os.path.join(root, "harshfinal")):
        dirs[:] = [x for x in dirs if x != "__pycache__"]
        for f in files:
            p = os.path.relpath(os.path.join(d, f), root).replace(os.sep, "/")
            if p != MAN:
                out.append(p)
    out += [p for p in EXTRA if os.path.exists(os.path.join(root, p))]
    return sorted(set(out))


def generate(root):
    lines = ["%s  %s\n" % (sha(os.path.join(root, p)), p) for p in shipped(root)]
    with open(os.path.join(root, MAN), "w") as f:
        f.write("".join(lines))
    return len(lines)


def read_manifest(path):
    res = []
    for l in open(path):
        l = l.rstrip("\n")
        if not l or l.startswith("#"):
            continue
        h, _, p = l.partition("  ")
        res.append((h, p))
    return res


def read_tsv(path):
    res = {}
    for l in open(path):
        l = l.rstrip("\n")
        if not l or l.startswith("#"):
            continue
        c = l.split("\t")
        res[c[0]] = c[1:]
    return res


def verify(root, expect=None):
    problems = []
    mp = os.path.join(root, MAN)
    if not os.path.exists(mp):
        return ["missing " + MAN], {}
    if expect and sha(mp) != expect:
        problems.append("REFUSED: sha256 of %s is %s, the dispatch named %s" % (MAN, sha(mp), expect))
    listed = {}
    for h, p in read_manifest(mp):
        listed[p] = h
        fp = os.path.join(root, p)
        if not os.path.isfile(fp):
            problems.append("listed but missing: " + p)
        elif sha(fp) != h:
            problems.append("hash differs: " + p)
    for p in shipped(root):
        if p not in listed:
            problems.append("shipped but not in the manifest: " + p)
    # the copy of F against the laptop's manifest
    fdir = os.path.join(root, "harshfinal", "F")
    lap = read_manifest(os.path.join(fdir, "MANIFEST.sha256"))
    subst = read_tsv(os.path.join(root, "harshfinal", "F-SUBSTITUTED.txt"))
    notshipped = {}
    for l in open(os.path.join(root, "harshfinal", "F-NOT-SHIPPED.txt")):
        l = l.rstrip("\n")
        if l and not l.startswith("#"):
            h, _, p = l.partition("  ")
            notshipped[p] = h
    n_same = n_sub = n_not = 0
    lapset = set()
    for h, p in lap:
        lapset.add(p)
        fp = os.path.join(fdir, p)
        if p in notshipped:
            n_not += 1
            if notshipped[p] != h:
                problems.append("F-NOT-SHIPPED.txt line for %s differs from the laptop manifest" % p)
            if os.path.exists(fp):
                problems.append("declared not shipped but present: " + p)
        elif p in subst:
            n_sub += 1
            frozen, shipped_h = subst[p][0], subst[p][1]
            if frozen != h:
                problems.append("F-SUBSTITUTED.txt frozen hash of %s is not the laptop manifest's" % p)
            if not os.path.isfile(fp) or sha(fp) != shipped_h:
                problems.append("substituted file differs from its declared shipped hash: " + p)
        else:
            if not os.path.isfile(fp):
                problems.append("laptop manifest names %s: missing and not declared" % p)
            elif sha(fp) != h:
                problems.append("F is not byte-identical to the laptop's file: " + p)
            else:
                n_same += 1
    for p in subst:
        if p not in lapset:
            problems.append("F-SUBSTITUTED.txt names %s, not in the laptop manifest" % p)
    for d, dirs, files in os.walk(fdir):
        for f in files:
            p = os.path.relpath(os.path.join(d, f), fdir).replace(os.sep, "/")
            if p not in lapset and p != "MANIFEST.sha256":
                problems.append("file under F that the laptop manifest does not list: " + p)
    stats = dict(cluster_lines=len(listed), laptop_lines=len(lap), identical=n_same, substituted=n_sub, not_shipped=n_not)
    return problems, stats


def selftest():
    d = tempfile.mkdtemp(prefix="manifest-selftest.")
    def w(p, t):
        fp = os.path.join(d, p)
        os.makedirs(os.path.dirname(fp), exist_ok=True)
        open(fp, "w").write(t)
    w("harshfinal/F/a.txt", "alpha\n")
    w("harshfinal/F/b.txt", "bravo sanitised\n")
    w("harshfinal/F/MANIFEST.sha256", "%s  a.txt\n%s  b.txt\n%s  gone/c.txt\n" % (hashlib.sha256(b"alpha\n").hexdigest(), "f" * 64, "e" * 64))
    w("harshfinal/F-SUBSTITUTED.txt", "# c\nb.txt\t%s\t%s\n" % ("f" * 64, hashlib.sha256(b"bravo sanitised\n").hexdigest()))
    w("harshfinal/F-NOT-SHIPPED.txt", "# c\n%s  gone/c.txt\n" % ("e" * 64))
    w("harshfinal/new.sh", "echo hi\n")
    w(".github/workflows/harsh-matrix-final.yml", "x\n")
    assert generate(d) == 7, "generate"
    problems, st = verify(d)
    assert not problems, problems
    assert st["identical"] == 1 and st["substituted"] == 1 and st["not_shipped"] == 1, st
    msha = sha(os.path.join(d, MAN))
    assert not verify(d, msha)[0]
    assert verify(d, "0" * 64)[0][0].startswith("REFUSED"), "wrong expected hash must be refused"
    # failure cases: an edited F file, an edited new file, an extra file, a missing declared substitution
    w("harshfinal/F/a.txt", "alpha!\n")
    pr = verify(d)[0]
    assert any("not byte-identical" in x for x in pr) and any("hash differs: harshfinal/F/a.txt" in x for x in pr), pr
    w("harshfinal/F/a.txt", "alpha\n")
    w("harshfinal/new.sh", "echo changed\n")
    assert any("hash differs: harshfinal/new.sh" in x for x in verify(d)[0])
    w("harshfinal/new.sh", "echo hi\n")
    w("harshfinal/extra.txt", "x\n")
    pr = verify(d)[0]
    assert any("shipped but not in the manifest: harshfinal/extra.txt" in x for x in pr), pr
    w("harshfinal/F/stray.txt", "x\n")
    pr = verify(d)[0]
    assert any("file under F that the laptop manifest does not list: stray.txt" in x for x in pr), pr
    print("manifest selftest OK")


if __name__ == "__main__":
    a = sys.argv[1:]
    if a == ["--selftest"]:
        selftest()
        sys.exit(0)
    if not a or a[0] not in ("generate", "verify"):
        sys.exit(__doc__)
    root = os.getcwd()
    expect = None
    i = 1
    while i < len(a):
        if a[i] == "--root":
            root = a[i + 1]; i += 2
        elif a[i] == "--expect-sha":
            expect = a[i + 1]; i += 2
        else:
            sys.exit(__doc__)
    if a[0] == "generate":
        print("wrote %s: %d lines" % (MAN, generate(root)))
    else:
        problems, st = verify(root, expect)
        for p in problems:
            print("MANIFEST PROBLEM:", p)
        if problems:
            print("manifest check FAILED: %d problem(s)" % len(problems))
            sys.exit(1)
        print("manifest check OK: %(cluster_lines)d lines of MANIFEST-CLUSTER.sha256; laptop manifest %(laptop_lines)d lines = %(identical)d byte-identical + %(substituted)d declared substitutions + %(not_shipped)d declared not shipped" % st)
