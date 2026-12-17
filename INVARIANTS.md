# Invariants

Every property this chain claims in public is listed here with the command that
fails if it stops being true. A claim without a failing command is not a claim,
it is a hope. `scripts/check.sh` runs all of them and exits non-zero if any
break.

Each row is one property. The command column is what `check.sh` runs.

| # | Property | Command that fails if it is false |
|---|----------|-----------------------------------|
| 1 | The tree builds from source | `go build ./...` |
| 2 | The genesis block re-derives from its own transaction, meets the target it claims, and hashes to the value in `chaincfg` | `go run ./cmd/genbuild` (exits non-zero, prints `result: true` for both networks) |
| 3 | The live chain is mined at its own proof-of-work limit, not simnet's nearly free one | `go test ./chaincfg -run TestCairnGenesisIsMinedAtItsOwnLimit` |
| 4 | Mainnet and the development network have distinct genesis blocks, limits and coinbase sentences | `go test ./chaincfg -run TestCairnNetworksHaveDistinctGenesis` |
| 5 | Difficulty never becomes easier than the proof-of-work limit | `go test ./blockchain -run TestCairnLWMANeverEasierThanPowLimit` |
| 6 | Difficulty tracks hashrate on every block and is bounded per block | `go test ./blockchain -run TestCairnLWMA` |
| 7 | The difficulty rule agrees with an independent Python implementation, block by block | `go test ./blockchain -run TestCairnLWMAMatchesPythonReference` |
| 8 | The subsidy decays continuously from 50 CRN to a 2 CRN floor and never rises | `go test ./blockchain -run 'TestCairnSubsidy\|TestCairnFloorFirstReached'` |
| 9 | Only hybrid (ML-DSA + ECDSA) outputs are spendable; legacy outputs are rejected | `go test ./blockchain -run 'TestCairnRejectsLegacyOutputs\|TestCairnOutputBoundaries'` |
| 10 | A hybrid spend costs the 1,438 vB the README quotes | `go test ./cmd/cairn-dev -run TestOneInOneOutIs1438` |
| 11 | A commitment receipt carries its payload and every proof folds back to its root | `go test ./cmd/cairn-dev -run 'TestReceiptCarriesPayloadAndProves\|TestReceiptRejectsChangedFile'` |
| 12 | Amounts are parsed as decimal text and never lose a unit through float64 | `go test ./cmd/cairn-dev -run TestSelectCoinsIsExact`, `go test ./cmd/internal/amount` |
| 13 | A clean machine can bring up two nodes, mine blocks and agree on the height | `go run ./cmd/cairn-local -b 10` |
| 14 | No file in the tree contains Chinese characters, and the only PDF is the English paper | `go run ./cmd/treecheck -text -pdfs` |
| 15 | No build step names a country-specific module mirror | `go run ./cmd/treecheck -mirrors` |
| 16 | No build script names the machine it was written on | `go run ./cmd/treecheck -paths` |
| 17 | The local devnet command is pure Go and shells out to no interpreter | `! grep -qE 'exec\.Command\("(bash\|sh\|curl\|python3?\|powershell\|cygpath)"' cmd/cairn-local/main.go` |
| 18 | The root module's tests pass | `go test ./...` |
| 19 | The wire module's tests pass | `cd wire && go test ./...` |
| 20 | A chain that has stalled for more than CairnStallTime can be mined at the minimum difficulty from CairnStallHeight on | `go test ./blockchain -run TestCairnStallRule` |
| 21 | The built-in CPU miner recomputes a template's difficulty as its timestamp advances, so the stall rule reaches it | `go test ./mining -run TestCairnTemplateRecalculatesDifficulty` |
| 22 | A block mined after a stall starts a fresh difficulty window (from CairnStallResetHeight) | `go test ./blockchain -run TestCairnStallWindowResets` |
| 23 | A first run is handed two default seeds on different hosts, the LisaHost seed first | `go test . -run TestDefaultCairnSeeds` |

## How a new property enters

When a bug is found, the fix lands in two commits: first a failing check that
describes the property, then the code change that makes it pass. The check is
added to this table and to `check.sh` in the same change. A property is never
deleted; when a rule changes, its row changes, because the history of what was
guaranteed is part of what the chain is.

## What is deliberately not here

Hashrate, price, adoption and "will anyone mine". Those are not properties of
the code; they are properties of the world, and no command can fail on them.
