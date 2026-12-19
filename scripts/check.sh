#!/usr/bin/env bash
# check.sh — run every invariant and fail loudly if any breaks.
#
# This is the one command that says whether the tree is still the chain the
# paper describes. Each line is one property from INVARIANTS.md; a red line is a
# broken promise, and the script exits non-zero so a build or a future script
# can fail on it instead of discovering it later.
#
#   scripts/check.sh
#
# Nothing here does arithmetic on money or bytes; that lives in Go. The script
# only runs the commands and reports what they said.
set -uo pipefail

SRC=${CAIRN_SRC:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$SRC"
GO=${GO:-go}
export GOPROXY=${GOPROXY:-https://proxy.golang.org,direct}
export GOFLAGS=${GOFLAGS:--mod=mod}

PASS=0
FAIL=0

# check NAME -- COMMAND... runs the command; PASS if it exits zero, FAIL otherwise.
check() {
	local name="$1"; shift
	if "$@" >/tmp/check.out 2>&1; then
		printf 'PASS  %s\n' "$name"
		PASS=$((PASS + 1))
	else
		printf 'FAIL  %s\n' "$name"
		sed 's/^/      /' /tmp/check.out | tail -8
		FAIL=$((FAIL + 1))
	fi
}

# grep-check NAME PATTERN -- COMMAND... runs the command and greps its output.
grep_check() {
	local name="$1" pattern="$2"; shift 2
	local out
	out=$("$@" 2>&1)
	if printf '%s' "$out" | grep -qE "$pattern"; then
		printf 'PASS  %s\n' "$name"
		PASS=$((PASS + 1))
	else
		printf 'FAIL  %s\n' "$name"
		printf '%s' "$out" | sed 's/^/      /' | tail -8
		FAIL=$((FAIL + 1))
	fi
}

check "1. builds from source"            "$GO" build ./...
grep_check "2. genesis re-derives and passes its own target" \
	'result[[:space:]]*:[[:space:]]*true' "$GO" run ./cmd/genbuild
check "3. live chain is mined at its own pow limit" \
	bash -c "cd '$SRC/chaincfg' && '$GO' test ./... -run TestCairnGenesisIsMinedAtItsOwnLimit -count=1"
check "4. the two networks have distinct genesis" \
	bash -c "cd '$SRC/chaincfg' && '$GO' test ./... -run TestCairnNetworksHaveDistinctGenesis -count=1"
check "5. difficulty is never easier than the pow limit" \
	"$GO" test ./blockchain -run TestCairnLWMANeverEasierThanPowLimit -count=1
check "6. difficulty tracks hashrate and is bounded" \
	"$GO" test ./blockchain -run TestCairnLWMA -count=1
check "7. difficulty agrees with the Python reference" \
	"$GO" test ./blockchain -run TestCairnLWMAMatchesPythonReference -count=1
check "8. subsidy decays to a floor and never rises" \
	"$GO" test ./blockchain -run 'TestCairnSubsidy|TestCairnFloorFirstReached' -count=1
check "9. only hybrid outputs are spendable" \
	"$GO" test ./blockchain -run 'TestCairnRejectsLegacyOutputs|TestCairnOutputBoundaries' -count=1
check "10. a hybrid spend costs 1,438 vB" \
	"$GO" test ./cmd/cairn-dev -run TestOneInOneOutIs1438 -count=1
check "11. a receipt carries its payload and proves" \
	"$GO" test ./cmd/cairn-dev -run 'TestReceiptCarriesPayloadAndProves|TestReceiptRejectsChangedFile' -count=1
check "12. amounts never pass through float64" \
	"$GO" test ./cmd/internal/amount -count=1
grep_check "13. a clean machine mines and agrees on height" \
	'peer height [0-9]+ \(should match the miner\)' "$GO" run ./cmd/cairn-local -b 10
check "14. the tree carries no Chinese text and no Chinese PDF" \
	"$GO" run ./cmd/treecheck -text -pdfs
check "15. no build step names a country-specific module mirror" \
	"$GO" run ./cmd/treecheck -mirrors
check "16. no build script names the machine it was written on" \
	"$GO" run ./cmd/treecheck -paths
check "17. the local devnet command is Go and shells out to no interpreter" \
	sh -c '! grep -qE "exec\.Command\(\"(bash|sh|curl|python3?|powershell|cygpath)\"" cmd/cairn-local/main.go'
# The invariants above say the chain still behaves; these two say the code that
# implements it still passes its own tests. wire/ is a separate module, so it
# needs its own run: `go test ./wire` from here fails to resolve the package.
check "18. the root module's tests pass" \
	"$GO" test ./...
check "19. the wire module's tests pass" \
	sh -c 'cd wire && "$0" test ./...' "$GO"
check "20. a stalled chain may be mined at the minimum difficulty" \
	"$GO" test ./blockchain -run TestCairnStallRule -count=1
check "21. the built-in miner recomputes difficulty as a template's time advances" \
	"$GO" test ./mining -run TestCairnTemplateRecalculatesDifficulty -count=1
check "22. a block after a stall starts a fresh difficulty window" \
	"$GO" test ./blockchain -run TestCairnStallWindowResets -count=1
check "23. a first run is given two seeds on two hosts, the first one primary" \
	"$GO" test . -run TestDefaultCairnSeeds -count=1
echo
echo "PASS $PASS  FAIL $FAIL"
if [ "$FAIL" -ne 0 ]; then
	echo "the chain broke a promise it makes in public"
	exit 1
fi
exit 0
