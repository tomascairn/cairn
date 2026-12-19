Cairn 0.3.19
===========

Cairn is a proof-of-work chain with a block subsidy that never ends. Bitcoin's
subsidy halves every four years until it reaches zero, and from then on miners
are paid by fees alone. Cairn's decays continuously to a floor of 2 CRN per block
and stays there: the supply has no cap, and the security budget has no term.

Every output is spendable only with two signatures over the same digest, one from
an elliptic-curve key and one from a lattice key. Breaking either scheme alone
does not move a coin. A hybrid spend - one input, one output, one signature of each kind -
weighs 1,438 virtual bytes.

There is no premine, no sale, no foundation and no roadmap. The first block pays
fifty coins to a program no key is known for.

Consensus is what this code does. `docs/cairn.pdf` describes it.

Download a binary
-----------------

You do not need Go to mine. Download the two files for your platform from
the release page; there is nothing to install:

    cairn-windows-amd64.exe          Windows x64
    cairn-linux-amd64                Linux x64
    cairn-anchor-windows-amd64.exe   Windows x64 (keys, anchoring)
    cairn-anchor-linux-amd64         Linux x64 (keys, anchoring)

All four are single statically linked executables. Put a pair in one folder,
run `cairn-anchor keygen -out key.json` once to create the key that owns
what you mine (it prints the address), then start `cairn` with
`--miningkey=key.json --generate` as shown under "Mine the live chain"
below. Building from source is only needed if you want to change the code.

`cairn-anchor` also commits files to the chain and writes a receipt for
each commitment. The receipt is written as `pending` the moment the
transaction is broadcast, so a process that is closed, killed or loses
its network while waiting still leaves the transaction on chain and a
record of it on disk. Finish it with

    cairn-anchor receipt -txid <id> -out receipt.json -file <file> -net cairn

which rebuilds the block proof from the chain, and then

    cairn-anchor verify -receipt receipt.json -file <file>

which checks the file against the block header without trusting this
node, this repository or the tool that produced the receipt.

`cairn-anchor send` is the plain transfer the same key can make:

    cairn-anchor send -key key.json -to <address> -amount 1.5

It scans the whole chain for outputs the key owns, takes as many as the
amount needs (largest first), pays the amount to that address, returns the
change to the next unused key index, signs every input with both schemes,
and waits for the block.

The binary is a Cairn node by default: with no network flag it opens port
21001, prints its genesis hash at startup, and joins this chain. The Bitcoin
main network is reachable only by asking for it with `--bitcoin`.

Getting the code
----------------

    git clone https://github.com/tomascairn/cairn.git
    cd cairn

or download the source tarball attached to the release and unpack it. Either way
you get this README, the paper in `docs/cairn.pdf`, and the source.

Requirements
------------

Go 1.26.10 or newer. The mining command is a Go program, so it needs nothing else -
no shell, no `curl`, no `python3`, no Git Bash or WSL on Windows. The verification
script `scripts/check.sh` additionally wants `bash`; that is only for checking, not
for mining. `git` is only needed for the clone above.

The first build downloads the module dependencies from the Go module proxy, so it
needs a network path to that proxy. If the `go: downloading` lines stop advancing,
your network cannot reach `proxy.golang.org`; set `GOPROXY` to a mirror you can
reach and run the command again - it keeps a `GOPROXY` already in your environment.

Run the development chain
-------------------------

Two things about this are easy to get wrong, and neither one says anything when
it fails. The miner does not produce a block unless the node has at least one
peer, and `--miningaddr` on its own does nothing: `--generate` is what starts it.

So the shortest path is one command:

    go run ./cmd/cairn-local

It takes the same flags a script would: `-b N` for a target height, `-t SECONDS`
for a deadline, `--keep` to leave both nodes running.

It starts two nodes on this machine, mines, and prints the height, the difficulty
at two blocks, and the coins the mining key owns. Seconds, not minutes. Expect it
to overshoot whatever height you ask for: the development chain starts at an easy
proof-of-work limit, so the first couple of hundred blocks arrive almost at once
before the difficulty settles.

A successful run ends in a way you can check by eye:

    height    NNN
    ...
    peer height NNN (should match the miner)

The two heights are the same number, and `spendable outputs for the mining
address:` is greater than zero. If instead the command prints `stalled at height`,
`the miner node never answered`, or a peer height that differs from the miner's,
something on this machine is in the way - a port already in use, or a node from an
earlier run still answering - and the logs it names are where to look.

Mine the live chain
-------------------

The live chain is running. With the release binaries it is two commands:

    cairn-anchor-windows-amd64.exe keygen -out key.json
    cairn-windows-amd64.exe --miningkey=key.json --generate

`--miningkey` reads the mining address out of the key file, so nothing has to be
copied between windows, and the node joins the primary seed at `216.36.87.196:21001`
and the backup seed at `45.76.195.30:21001` by itself when no peer was named.
`--connect` or `--addpeer` replaces those seeds;
`--miningaddr=<address>` still works if you would rather name the address.

Within a second of starting, the log shows `Network cairn: genesis
00000000e1f3...`, `CPU miner started`, and `New valid peer
216.36.87.196:21001` (the primary seed). A first run downloads the chain from
that peer; once the log says it caught up to a block, the miner is working on
the tip. `keygen` printed the address the coins go to; keep `key.json`, it is
what spends them.

From a source checkout the same thing is:

    go build -o cairn . && go build -o cairn-anchor ./cmd/cairn-anchor
    ./cairn-anchor keygen -out key.json
    ./cairn --miningkey=key.json --generate

The miner produces no block unless it has a peer, so a machine that cannot reach
the seed mines nothing. A machine with no public address can still mine: it
connects out to the seed and its blocks are relayed from there. The key file is
what spends the coins, so keep it.

Mining with a GPU
-----------------

The built-in miner hashes on the CPU. A GPU can mine the same header through
stratum: `scripts/stratum_bridge.py` asks the node for a block template and
speaks stratum v1 to any sha256d miner, and submits the block itself when a
nonce meets the network target. The coinbase still pays the address the node
was started with.

Start the node with its RPC server on (it is off when no rpcuser/rpcpass is
given), then the bridge, then the miner:

    cairn-windows-amd64.exe --miningkey=key.json --generate --rpclisten=127.0.0.1:21002 --rpcuser=u --rpcpass=p --notls
    python scripts/stratum_bridge.py --user u --pass p
    ccminer-x64.exe -a sha256d -o stratum+tcp://127.0.0.1:3333 -u x -p x

`stratum_bridge.py` is standard-library Python 3 only. It builds one stratum
job per block template, sends the coinbase in two halves around an 8-byte
extranonce, hands out merkle branches when the template carries transactions,
and broadcasts a fresh job to every connected miner whenever the previous
block changes.

The bridge is the part Cairn ships; the miner is any sha256d stratum client.
Tested with ccminer 2.3.1 (tpruvot, `-a sha256d`) on an RTX 4060 Laptop at
about 1.5 GH/s, and with cpuminer-opt 26.1 as a CPU stratum client; cgminer,
bfgminer (`-S opencl`) and older ccminer builds speak the same protocol.

That ccminer is a CUDA 10 build: it carries kernels for Kepler (GTX 6xx/7xx)
and later, and runs on newer cards through the driver's PTX JIT. A card older
than that needs a miner built for its own CUDA version; the bridge does not
change.

Difficulty
----------

Difficulty is recalculated on every block from a linearly weighted average of
the last 90 solve times (LWMA-1): blocks faster than the ten-minute target
raise it, slower blocks lower it, and one block can move it by at most a factor
of two. The target is never allowed to be easier than the proof-of-work limit.

An average can only read blocks that already exist, so on its own it cannot
recover from a chain that has stopped: if a burst of hashrate lifts difficulty
and then leaves, no block is found and difficulty never comes back down. From
block 727 on, a block whose parent is more than 20 minutes old may be mined at
the minimum difficulty (bits 1d00ffff) - the rule Bitcoin's test networks
carry. A chain with one laptop left can therefore always find its next block.
A block that arrived after a stall starts a fresh window from block 728 on, so the
difficulty that caused the stall is not averaged back in.

Verifying
---------

The genesis block is the one block that no node validates, so it is checked by a
program that re-derives it from the transaction it stores:

    go run ./cmd/genbuild

It prints both networks' genesis blocks and exits non-zero if a merkle root does
not match, if a block does not meet the target it claims, or if the hash differs
from the one in `chaincfg`. The live chain starts at

    00000000e1f3d9259b41bea8ea11c45fd0f4eda9afee932ed1e7815438fa30f7

Two builds of this revision, one on Windows/amd64 and one on Ubuntu/amd64 under
WSL2, independently produce that hash and the development chain's
`06f3f3836c7cb1006720fdcd66b4b2f549808e639219bf4c7a2db5a58ce0712f`.

The hybrid spending rule has its own tests:

    go test ./blockchain/ ./cmd/...

Every promise above is also a failing command. `scripts/check.sh` runs them all -
re-derives the genesis, mines a clean chain, checks the subsidy and difficulty
rules against the reference, asserts no money or byte arithmetic goes through
`float64`, and scans the tree for text and paths that must not ship. It needs
only `go` and a shell, and it ends in `PASS 23  FAIL 0`. `INVARIANTS.md` lists
what each check asserts.

License
-------

ISC, inherited from btcd, which is the code this is forked from. Cairn's own files
carry the same terms. The full text is in `LICENSE`.
