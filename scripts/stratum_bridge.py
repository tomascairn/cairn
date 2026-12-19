#!/usr/bin/env python3
"""Solo stratum bridge for Cairn: getblocktemplate -> stratum v1.

The built-in miner hashes on the CPU. This script lets a GPU (or any
sha256d stratum miner) mine the same chain: it asks a local Cairn node
for a block template and speaks stratum v1 (mining.subscribe,
mining.authorize, mining.set_difficulty, mining.notify, mining.submit)
to the miner. The coinbase pays the address the node was started with
(--miningaddr or --miningkey), exactly as with the CPU miner.

The node must have its RPC server on, because getblocktemplate is how the
bridge learns the header, target and coinbase:

    cairn --miningkey=key.json --generate \
          --rpclisten=127.0.0.1:21002 --rpcuser=u --rpcpass=p --notls

Then start the bridge and a miner:

    python3 scripts/stratum_bridge.py --user u --pass p
    ccminer-x64.exe -a sha256d -o stratum+tcp://127.0.0.1:3333 -u x -p x

Only the Python standard library is needed. When a nonce beats the
network target the bridge builds the block and calls submitblock itself.
"""
import argparse
import base64
import hashlib
import json
import socket
import struct
import threading
import time
import urllib.request

DIFF1_TARGET = int("00000000ffff0000000000000000000000000000000000000000000000000000", 16)
EN2_SIZE = 4

VERBOSE = False
SHARE_DIFF = 0.001
RPC_URL = "http://127.0.0.1:21002/"
RPC_AUTH = ""


def log(*a):
    print(time.strftime("%H:%M:%S"), *a, flush=True)


def rpc(method, params=None):
    body = json.dumps({"jsonrpc": "1.0", "id": "1", "method": method,
                       "params": params or []}).encode()
    headers = {"Content-Type": "text/plain"}
    if RPC_AUTH:
        headers["Authorization"] = RPC_AUTH
    req = urllib.request.Request(RPC_URL, data=body, headers=headers)
    with urllib.request.urlopen(req, timeout=30) as r:
        out = json.load(r)
    if out.get("error"):
        raise RuntimeError("rpc %s: %s" % (method, out["error"]))
    return out.get("result")


def sha256d(b):
    return hashlib.sha256(hashlib.sha256(b).digest()).digest()


def compact_size(n):
    if n < 0xfd:
        return bytes([n])
    if n <= 0xffff:
        return b"\xfd" + struct.pack("<H", n)
    return b"\xfe" + struct.pack("<I", n)


def read_compact(b, i):
    v = b[i]
    if v < 0xfd:
        return v, i + 1
    if v == 0xfd:
        return struct.unpack("<H", b[i + 1:i + 3])[0], i + 3
    if v == 0xfe:
        return struct.unpack("<I", b[i + 1:i + 5])[0], i + 5
    return struct.unpack("<Q", b[i + 1:i + 9])[0], i + 9


def parse_coinbase(data_hex):
    """Split a template coinbase into version, scriptSig, outputs, locktime."""
    b = bytes.fromhex(data_hex)
    i = 0
    version = b[i:i + 4]
    i += 4
    n_in, i = read_compact(b, i)
    if n_in != 1:
        raise ValueError("coinbase with %d inputs" % n_in)
    i += 36  # outpoint
    sl, i = read_compact(b, i)
    script = b[i:i + sl]
    i += sl
    i += 4  # sequence
    out_start = i
    n_out, i = read_compact(b, i)
    for _ in range(n_out):
        i += 8
        l, i = read_compact(b, i)
        i += l
    outputs = b[out_start:i]
    locktime = b[i:i + 4]
    return version, script, outputs, locktime


def reverse_byte_order(hexstr):
    """Stratum's prevhash: byte-reverse each 32-bit word, then reverse all."""
    b = bytearray(bytes.fromhex(hexstr))
    for i in range(8):
        w = b[i * 4:i * 4 + 4]
        b[i * 4:i * 4 + 4] = w[::-1]
    return bytes(b[::-1]).hex()


def merkle_branch_for_first(leaves):
    """The merkle branch for leaf 0 (the coinbase), hashes in internal order."""
    branch = []
    level = list(leaves)
    while len(level) > 1:
        if len(level) % 2 == 1:
            level.append(level[-1])
        branch.append(level[1])
        level = [sha256d(level[i] + level[i + 1]) for i in range(0, len(level), 2)]
    return branch


def merkle_root_from_branch(coinbase_hash, branch):
    h = coinbase_hash
    for sib in branch:
        h = sha256d(h + sib)
    return h


class Job:
    next_id = 1

    def __init__(self, t):
        self.id = Job.next_id
        Job.next_id += 1
        version, script, outputs, locktime = parse_coinbase(t["coinbasetxn"]["data"])

        # The BIP34 height push starts the scriptSig; the rest is the
        # /P2SH/btcd/ tag. The extranonce goes between the two.
        first = script[0]
        if 1 <= first <= 0x4b:
            height_push, rest = script[:1 + first], script[1 + first:]
        else:
            height_push, rest = script, b""

        script_len = len(height_push) + 4 + EN2_SIZE + len(rest)
        self.coinb1 = version + b"\x01" + b"\x00" * 32 + b"\xff\xff\xff\xff" + \
            compact_size(script_len) + height_push
        self.coinb2 = rest + b"\xff\xff\xff\xff" + outputs + locktime

        txs = t.get("transactions") or []
        txids = [bytes.fromhex(x.get("hash", x.get("txid")))[::-1] for x in txs]
        self.txs_data = b"".join(bytes.fromhex(x["data"]) for x in txs)
        self.n_txs = 1 + len(txs)
        # The tree shape does not depend on the coinbase hash, so a placeholder
        # gives the same branch for leaf 0 as the real coinbase will.
        self.branch = merkle_branch_for_first([b"\x00" * 32] + txids)

        self.version = t["version"] & 0xffffffff
        self.bits = t["bits"]
        self.bits_int = int(t["bits"], 16)
        self.prevhash = t["previousblockhash"]
        self.target = int(t["target"], 16)
        self.height = t["height"]
        self.curtime = t["curtime"]
        self.txcount = self.n_txs

    def notify_params(self, en1_hex, clean=True):
        return [str(self.id),
                reverse_byte_order(self.prevhash),
                self.coinb1.hex(), self.coinb2.hex(),
                [x.hex() for x in self.branch],
                "%08x" % self.version,
                self.bits,
                "%08x" % (self.curtime & 0xffffffff),
                clean]


class State:
    def __init__(self):
        self.lock = threading.Lock()
        self.job = None
        self.clients = []

    def broadcast(self, job):
        with self.lock:
            clients = list(self.clients)
        for send, en1h in clients:
            try:
                send({"id": None, "method": "mining.notify",
                      "params": job.notify_params(en1h, True)})
            except Exception as e:
                log("broadcast error", repr(e))

    def fetch_job(self):
        t = rpc("getblocktemplate", [{"capabilities": ["coinbasetxn"]}])
        old = self.job
        if old is not None and old.prevhash == t["previousblockhash"] and \
                old.height == t["height"] and \
                old.txcount == 1 + len(t.get("transactions") or []):
            return None
        j = Job(t)
        with self.lock:
            self.job = j
        return j


def client_thread(conn, addr, state):
    log("miner connected", addr[0], addr[1])
    en1 = hashlib.sha256((str(addr) + str(time.time())).encode()).digest()[:4]
    send = None
    try:
        f = conn.makefile("rwb", buffering=0)
        write_lock = threading.Lock()

        def send(obj):
            data = (json.dumps(obj) + "\n").encode()
            if VERBOSE:
                log("send", data[:220])
            with write_lock:
                f.write(data)

        with state.lock:
            state.clients.append((send, en1.hex()))

        while True:
            line = f.readline()
            if not line:
                break
            if VERBOSE:
                log("recv", line[:200])
            try:
                msg = json.loads(line)
            except Exception:
                continue
            m = msg.get("method")
            mid = msg.get("id")
            if m == "mining.subscribe":
                send({"id": mid, "result": [
                    [["mining.notify", "cairn"], ["mining.set_difficulty", "cairn"]],
                    en1.hex(), EN2_SIZE], "error": None})
            elif m == "mining.authorize":
                send({"id": mid, "result": True, "error": None})
                send({"id": None, "method": "mining.set_difficulty", "params": [SHARE_DIFF]})
                with state.lock:
                    j = state.job
                if j is not None:
                    send({"id": None, "method": "mining.notify",
                          "params": j.notify_params(en1.hex(), True)})
            elif m == "mining.configure":
                # BIP310 version rolling is optional; an empty result says the
                # pool offers no extensions and the miner falls back to plain
                # notify. Without this some miners never send a share.
                send({"id": mid, "result": {}, "error": None})
            elif m in ("mining.suggest_difficulty", "mining.suggest_target"):
                # A suggestion only; the pool keeps the difficulty it chose.
                send({"id": mid, "result": True, "error": None})
            elif m == "mining.submit":
                try:
                    p = msg["params"]
                    job_id, en2h, ntimeh, nonceh = p[1], p[2], p[3], p[4]
                    with state.lock:
                        j = state.job
                    if j is None or str(j.id) != str(job_id):
                        send({"id": mid, "result": False, "error": [21, "stale share", None]})
                        continue
                    en2 = bytes.fromhex(en2h)
                    coinbase = j.coinb1 + en1 + en2 + j.coinb2
                    root = merkle_root_from_branch(sha256d(coinbase), j.branch)
                    hdr = struct.pack("<I", j.version) + bytes.fromhex(j.prevhash)[::-1] + root + \
                        struct.pack("<I", int(ntimeh, 16)) + struct.pack("<I", j.bits_int) + \
                        struct.pack("<I", int(nonceh, 16))
                    h = sha256d(hdr)
                    val = int.from_bytes(h, "little")
                    diff = DIFF1_TARGET / val if val else float("inf")
                    if val <= j.target:
                        block_bytes = hdr + compact_size(j.n_txs) + coinbase + j.txs_data
                        res = rpc("submitblock", [block_bytes.hex()])
                        log("BLOCK FOUND h=%d %s -> submitblock %r" % (j.height, h[::-1].hex(), res))
                        send({"id": mid, "result": True, "error": None})
                    elif val <= int(DIFF1_TARGET / SHARE_DIFF):
                        log("accepted share diff %.3f" % diff)
                        send({"id": mid, "result": True, "error": None})
                    else:
                        log("rejected share (low diff %.6f)" % diff)
                        send({"id": mid, "result": False,
                              "error": [23, "low difficulty share", None]})
                except Exception as e:
                    log("submit error", repr(e))
                    send({"id": mid, "result": False, "error": [20, "bad submit: %s" % e, None]})
            elif mid is not None:
                # mining.extranonce.subscribe and anything else is harmless.
                send({"id": mid, "result": True, "error": None})
    except Exception as e:
        log("miner error", addr[0], addr[1], repr(e))
    finally:
        if send is not None:
            try:
                with state.lock:
                    state.clients = [c for c in state.clients if c[0] is not send]
            except Exception:
                pass
        try:
            conn.close()
        except Exception:
            pass
        log("miner disconnected", addr[0], addr[1])


def main():
    global VERBOSE, SHARE_DIFF, RPC_URL, RPC_AUTH
    ap = argparse.ArgumentParser(description="Solo stratum bridge for Cairn.")
    ap.add_argument("--rpc", default="127.0.0.1:21002", help="node RPC address (default 127.0.0.1:21002)")
    ap.add_argument("--user", default="", help="node RPC user (--rpcuser)")
    ap.add_argument("--pass", dest="password", default="", help="node RPC password (--rpcpass)")
    ap.add_argument("--listen", default="127.0.0.1", help="stratum listen address (default 127.0.0.1)")
    ap.add_argument("--port", type=int, default=3333, help="stratum listen port (default 3333)")
    ap.add_argument("--share-diff", type=float, default=0.001, help="minimum share difficulty (default 0.001)")
    ap.add_argument("--verbose", action="store_true", help="log every stratum message")
    args = ap.parse_args()

    VERBOSE = args.verbose
    SHARE_DIFF = args.share_diff
    RPC_URL = "http://%s/" % args.rpc
    if args.user or args.password:
        RPC_AUTH = "Basic " + base64.b64encode(("%s:%s" % (args.user, args.password)).encode()).decode()

    state = State()
    state.fetch_job()
    first = state.job
    if first is None:
        raise SystemExit("the node returned no block template")
    log("template height %d bits %s" % (first.height, first.bits))

    srv = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    srv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    srv.bind((args.listen, args.port))
    srv.listen(16)
    log("listening on %s:%d" % (args.listen, args.port))

    def accept():
        while True:
            conn, addr = srv.accept()
            threading.Thread(target=client_thread, args=(conn, addr, state), daemon=True).start()

    threading.Thread(target=accept, daemon=True).start()

    while True:
        try:
            j = state.fetch_job()
            if j is not None:
                log("new job h=%d bits=%s" % (j.height, j.bits))
                state.broadcast(j)
        except Exception as e:
            log("poll error", repr(e))
        time.sleep(2)


if __name__ == "__main__":
    main()
