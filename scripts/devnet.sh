#!/usr/bin/env bash
# devnet.sh — bring up a local Cairn chain, mine it, and print what it is.
#
# Two nodes, not one. The CPU miner's generateBlocks loop sleeps and retries
# while the node has no connected peer, so a single-node chain accepts
# setgenerate, logs "CPU miner started", and then mines nothing at all. The
# second node exists only to be that peer.
#
#   scripts/devnet.sh [-b N] [-t SECONDS] [--keep]
#
#   -b N        mine until the chain is at least N blocks tall (default 10)
#   -t SECONDS  give up after this long (default 180)
#   --keep      leave both nodes running when the script exits
#
# Expect -b to overshoot. The development chain starts at the easy limit, where a
# block costs about two hashes, so the first couple of hundred blocks arrive
# inside the first second and only then does LWMA tighten to the target. Asking
# for ten blocks gives you something like a hundred and fifty; that is the chain
# working, not the script counting wrong.
#
# Every number printed here comes from the node or from cairn-anchor. Nothing in
# this script does arithmetic on money or on bytes.
set -euo pipefail

SRC=${CAIRN_SRC:-$(cd "$(dirname "$0")/.." && pwd)}
GO=${GO:-go}
export GOPROXY=${GOPROXY:-https://proxy.golang.org,direct}
export GOFLAGS=${GOFLAGS:--mod=mod}

TARGET=10
TIMEOUT=180
KEEP=0
while [ $# -gt 0 ]; do
	case "$1" in
	-b) TARGET=$2; shift 2 ;;
	-t) TIMEOUT=$2; shift 2 ;;
	--keep) KEEP=1; shift ;;
	*) echo "unknown argument: $1" >&2; exit 2 ;;
	esac
done

# The native binaries want a Windows path under MSYS, and the shell wants the
# MSYS one. On a real POSIX machine the two are the same, and cygpath does not
# exist, so detect instead of assuming.
if command -v cygpath >/dev/null 2>&1; then
	W=$(cygpath -m "$SRC")
	EXE=.exe
else
	W=$SRC
	EXE=
fi
BIN=$SRC/.bin
MINER_DATA=$W/.dev/devnet/miner
PEER_DATA=$W/.dev/devnet/peer
LOG=$SRC/.dev/devnet
KEY=$W/.dev/devnet/key.json
RPCUSER=u
RPCPASS=p
MINER_RPC=21102
PEER_RPC=21104

say() { printf '%s\n' "$*"; }

rpc() { # rpc <port> <method> [params-json]
	curl -s --user "$RPCUSER:$RPCPASS" -H 'content-type: text/plain' \
		--data "{\"jsonrpc\":\"1.0\",\"id\":\"devnet\",\"method\":\"$2\",\"params\":${3:-[]}}" \
		"http://127.0.0.1:$1/"
}

plain() { # stdin: a JSON-RPC response, stdout: the result, alone
	python3 -c '
import json, sys
d = json.load(sys.stdin)
if d.get("error"):
    sys.exit(d["error"])
r = d["result"]
print(r if not isinstance(r, (dict, list)) else json.dumps(r))
'
}

field() { # field <name>: stdin has a JSON-RPC response whose result is an object
	python3 -c "
import json, sys
print(json.load(sys.stdin)['result']['$1'])
"
}

say "building"
# Relative output paths: go is a native binary and does not translate MSYS paths
# like /d/..., so -o "$BIN/x.exe" would land in a directory literally named /d.
(cd "$SRC" && "$GO" build -o .bin/cairn"$EXE" . &&
	"$GO" build -o .bin/pqwallet"$EXE" ./cmd/pqwallet &&
	"$GO" build -o .bin/cairn-anchor"$EXE" ./cmd/cairn-anchor)

# Every node on this machine, by name. bash's kill does not reliably end a
# native Windows child here, and a node left over from an earlier run answers
# on the same ports with an old chain — the script would then report the height
# of a chain it did not start. This is a dev script; it owns the machine.
kill_nodes() {
	if command -v powershell >/dev/null 2>&1; then
		powershell -NoProfile -Command \
			"Stop-Process -Name cairn -Force -ErrorAction SilentlyContinue" >/dev/null 2>&1 || true
	else
		pkill -f "\.bin/cairn" 2>/dev/null || true
	fi
	for _ in $(seq 1 40); do
		curl -s -o /dev/null "http://127.0.0.1:$MINER_RPC/" && sleep 0.2 || return 0
	done
	say "a node is still answering on 127.0.0.1:$MINER_RPC"
	exit 1
}
kill_nodes

mkdir -p "$LOG"
rm -rf "$SRC/.dev/devnet/miner" "$SRC/.dev/devnet/peer"
mkdir -p "$SRC/.dev/devnet"

# The key outlives the chain: a fresh chain is worthless, but the seed is the
# one thing worth not regenerating on every run.
if [ ! -f "$SRC/.dev/devnet/key.json" ]; then
	"$BIN/cairn-anchor$EXE" keygen -out "$KEY" -net cairntest
fi
ADDR=$(python3 -c "
import json
print(json.load(open(r'$KEY'))['address'])
")
say "mining address $ADDR"

cleanup() {
	if [ "$KEEP" = "1" ]; then
		say "leaving both nodes up (miner rpc 127.0.0.1:$MINER_RPC)"
		return
	fi
	kill "$MINER_PID" "$PEER_PID" 2>/dev/null || true
	kill_nodes
}
trap cleanup EXIT

say "starting the miner"
"$BIN/cairn$EXE" --cairntest --datadir="$MINER_DATA" \
	--rpcuser="$RPCUSER" --rpcpass="$RPCPASS" --notls \
	--listen=127.0.0.1:21101 --rpclisten=127.0.0.1:$MINER_RPC \
	--miningaddr="$ADDR" >"$LOG/miner.log" 2>&1 &
MINER_PID=$!

say "starting the peer, which is what lets the miner work"
"$BIN/cairn$EXE" --cairntest --datadir="$PEER_DATA" \
	--rpcuser="$RPCUSER" --rpcpass="$RPCPASS" --notls \
	--listen=127.0.0.1:21103 --rpclisten=127.0.0.1:$PEER_RPC \
	--connect=127.0.0.1:21101 >"$LOG/peer.log" 2>&1 &
PEER_PID=$!

deadline=$((SECONDS + TIMEOUT))
until rpc "$MINER_RPC" getblockcount | plain >/dev/null 2>&1; do
	[ "$SECONDS" -lt "$deadline" ] || {
		say "the miner node never answered on 127.0.0.1:$MINER_RPC; see $LOG/miner.log"
		exit 1
	}
	sleep 0.3
done

GENESIS=$(rpc "$MINER_RPC" getblockhash '[0]' | plain)
say "genesis $GENESIS"
rpc "$MINER_RPC" setgenerate '[true, -1]' | plain >/dev/null

say "mining to height $TARGET"
while :; do
	HEIGHT=$(rpc "$MINER_RPC" getblockcount | plain)
	[ "$HEIGHT" -ge "$TARGET" ] && break
	[ "$SECONDS" -lt "$deadline" ] || {
		say "stalled at height $HEIGHT; see $LOG/miner.log"
		exit 1
	}
	sleep 0.5
done

# Stop mining before reading, so the numbers below describe one chain state.
# Blocks the miner had already submitted keep landing for a moment after the
# stop, so the height is read again once the two nodes agree rather than reused
# from the loop above.
rpc "$MINER_RPC" setgenerate '[false]' | plain >/dev/null
for _ in $(seq 1 30); do
	a=$(rpc "$MINER_RPC" getblockcount | plain)
	b=$(rpc "$PEER_RPC" getblockcount | plain)
	[ "$a" = "$b" ] && break
	sleep 0.2
done
HEIGHT=$a

say ""
say "height    $HEIGHT"
say "best      $(rpc "$MINER_RPC" getblockhash "[$HEIGHT]" | plain)"
for h in 1 "$HEIGHT"; do
	HASH=$(rpc "$MINER_RPC" getblockhash "[$h]" | plain)
	HDR=$(rpc "$MINER_RPC" getblockheader "[\"$HASH\"]")
	say "block $h  bits $(echo "$HDR" | field bits)  difficulty $(echo "$HDR" | field difficulty)"
done

say ""
COINS=$("$BIN/cairn-anchor$EXE" utxos -key "$KEY" -net cairntest \
	-rpc 127.0.0.1:$MINER_RPC -user "$RPCUSER" -pass "$RPCPASS" || true)
COUNT=$(printf '%s\n' "$COINS" | tr -d '\r' | grep -c ' CRN ' || true)
say "spendable outputs for the mining address: $COUNT"
printf '%s\n' "$COINS" | head -3
if [ "${COUNT:-0}" -gt 3 ]; then
	say "  ... $((COUNT - 3)) more; run cairn-anchor utxos for the list"
fi

say ""
say "peer height $(rpc "$PEER_RPC" getblockcount | plain) (should match the miner)"
say "logs $LOG/miner.log $LOG/peer.log"
