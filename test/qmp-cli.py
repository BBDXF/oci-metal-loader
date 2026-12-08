#!/usr/bin/env python3
"""Tiny QMP/PPM helper for the remote e2e scripts (no third-party modules).
  qmp-cli.py SOCK cmd NAME [JSON-ARGS]     run one QMP command, print the JSON reply ("return" or "error")
  qmp-cli.py SOCK hmp 'info usb'           human-monitor-command
  qmp-cli.py SOCK screendump FILE.ppm      outer display dump
  qmp-cli.py ppm FILE.ppm                  print: mean=<0-255> nonblack=<fraction> colors=<distinct> topcolor=<r,g,b> topfrac=<fraction>
"""
import json, socket, sys, collections

def qmp(path, name, args=None, timeout=15):
    s = socket.socket(socket.AF_UNIX); s.settimeout(timeout); s.connect(path)
    f = s.makefile("rw"); f.readline()
    def call(n, a=None):
        f.write(json.dumps({"execute": n, **({"arguments": a} if a else {})}) + "\n"); f.flush()
        while True:
            r = json.loads(f.readline())
            if "return" in r or "error" in r: return r
    call("qmp_capabilities"); r = call(name, args); s.close(); return r

def ppm(path):
    d = open(path, "rb").read()
    parts = d.split(None, 4)
    w, h, mx = int(parts[1]), int(parts[2]), int(parts[3])
    # header "P6 w h max\n" then raw RGB
    hdr = len(b" ".join(parts[:4])) + 1
    px = d[hdr:hdr + w * h * 3]
    n = w * h; tot = 0; nb = 0; cnt = collections.Counter()
    step = max(1, n // 40000)
    for i in range(0, n, step):
        r, g, b = px[3*i], px[3*i+1], px[3*i+2]
        tot += (r + g + b) / 3; cnt[(r // 16, g // 16, b // 16)] += 1
        if r + g + b > 24: nb += 1
    m = max(1, sum(cnt.values())); top, c = cnt.most_common(1)[0]
    print("size=%dx%d mean=%.1f nonblack=%.3f colors=%d topcolor=%d,%d,%d topfrac=%.3f" % (w, h, tot / m, nb / m, len(cnt), top[0]*16, top[1]*16, top[2]*16, c / m))

if __name__ == "__main__":
    a = sys.argv[1:]
    if a[0] == "ppm": ppm(a[1]); sys.exit(0)
    sock, op = a[0], a[1]
    if op == "cmd": r = qmp(sock, a[2], json.loads(a[3]) if len(a) > 3 else None)
    elif op == "hmp": r = qmp(sock, "human-monitor-command", {"command-line": a[2]})
    elif op == "screendump": r = qmp(sock, "screendump", {"filename": a[2]})
    else: sys.exit("bad op")
    print(json.dumps(r)); sys.exit(0 if "return" in r else 1)
