# Optimal design

Answer to "what would this be if we started today with nothing built". It is
shorter than the version on disk, and three things are gone.

## The thesis

Bitcoin's money, on a chain whose coins cannot be taken by a quantum computer, not
even the ones already spent from.

That is one sentence, it is true, and nobody has shipped it. QRL tried in 2018 with
XMSS, which is stateful: a key may be used once, an address holds 1,024 of them by
default, and the wallet reconstructs the state before it can sign. Usable only by
the patient. ML-DSA is the 2024 NIST standard and is stateless: one seed, unlimited
signatures, the same ergonomics as ECDSA.

> **The `Money` section below is REJECTED.** On 2026-12-02 the project chose the
> whitepaper's issuance instead: 50 CRN start, continuous decay 50·e^(−h/420000),
> a permanent 2 CRN floor, no supply cap, 10-minute blocks. The implemented design
> lives in `whitepaper/cairn.md` and `blockchain/validate.go`. Do not build against
> this section.
## Money

Unchanged from Bitcoin, because changing it is how you lose the argument before it
starts.

| | |
|---|---|
| Max supply | 21,000,000 CRN |
| Block subsidy | 5 CRN, halving every 2,100,000 blocks |
| Block interval | 60 s |
| Epoch length | 2,100,000 × 60 s = 4.0 years, identical to Bitcoin's |
| Schedule ends | height 60,900,000, about 115.8 years |
| Actually issued | 20,999,999.727 CRN; 0.273 CRN is never issued |

The ten-fold finer block interval is the only economic change, and it exists for one
reason: a laptop that can mine one block a week can still take part, and the number
of people who ever receive a reward is ten times larger for the same issuance.

## Signatures

A new witness version, **v2**, whose program is a 32-byte hash of both public keys:

    program = sha256( ecdsa_pubkey || mldsa_pubkey )

There is no script tree and no key path. The chain does not need programmability,
so the spend is one template: four witness items — the ML-DSA signature, the ECDSA
signature, the ECDSA key, the ML-DSA key — and both signatures must verify over the
same BIP143 digest, computed with the witness program as the script code.

That digest choice is what makes signatures non-replayable: the program is inside
the signed message, so a signature for one output type cannot be moved to another.

A one-in, one-out spend is 1,438 vB. At 4 MWU per block that is 695 transactions every ten minutes.
Enough for an asset; not enough for payments, which is the point.

**One key per output**, enforced by the wallet and stated in the paper. Without it,
spending one output exposes the keys of every other output paying the same script.

## Rules start at the first block

Segwit is buried at height 1, not deployed by versionbits. A deployment exists to
move a live chain to new rules without splitting it; on this chain the first
spendable output is already a witness program, so there is nothing to migrate and
no signalling window worth waiting for.

The same logic applies to every later rule change, which is why there are eight
parameters and not eighty: a chain that has never had a legacy era should not carry
machinery built to survive one.

## No key on chain

Unspent outputs reveal a Merkle root and nothing else. A spend reveals the leaf that
spends it, which contains keys controlling only that output, which is being
destroyed in the same transaction.

This is the half of the security claim that no signature algorithm can make.
Bitcoin's 1.72 million BTC in pay-to-public-key outputs are exposed because the key
was written down in 2009; BIP-360 is still a draft proposal to stop doing that. A
chain born now simply never does it.

## Difficulty

Unchanged from the measured implementation: 90 intervals, linear weights, base is
the window mean target, solve times clamped to [15 s, 360 s], target clamped to ±2×
of the previous block.

At 60 s the clamps scale by six. The behaviour is the one already recorded: five
orders of magnitude of climb to equilibrium, then a 10% band.

Added after the 2026-12-15 stall: a block whose parent is more than 20 minutes old
may be mined at the difficulty floor (the rule of Bitcoin's test networks), on
mainnet from height 727; and from height 728 a block that followed a stall starts
a fresh window, so the difficulty that caused the stall is not averaged back in.

## Not in the design, deliberately

| Not added | Why |
|---|---|
| Premine, founder fund, treasury | the only claim that costs nothing is "there is nothing to explain" |
| Privacy | Monero owns it; a PQ ring signature is research, not a feature |
| Smart contracts | dilutes the asset and needs an execution environment btcd lacks |
| ASIC-resistant proof of work | a new block hash reaches every part of the codebase; it buys maybe three years, and it is the year you cannot spare |
| Tail emission | incompatible with the only property being sold |
| Anchoring as a headline | it is a tool in the repository, not a reason to hold the coin |

## What it does not fix

- **ASIC capture.** Three to five years after anyone cares, SHA-256d hardware takes
  the chain. Nothing in the protocol delays it.
- **51%.** A young chain is cheap to attack; the paper should carry the arithmetic,
  not a reassurance.
- **The mempool window.** Between broadcast and inclusion a spend's keys are public.
  Script paths shrink the exposure to one output; they do not remove it.
- **Demand.** Nothing here makes anyone want the coin. That is a market question,
  answered after launch if at all.

## The paper

Four pages, one table. Exposure, design, what it does not fix, references.

The draft on disk has nine tables, which is nine ways to be wrong, and none of them
carry the thesis. The measured difficulty series becomes one sentence with a number
in it; the signature sizes become one row of prose.

## Open items

1. The genesis coinbase sentence. Proposed: `Cairn genesis 2027: post-quantum from
   the first block.`
2. The initial difficulty, set from the hashrate expected at launch.
