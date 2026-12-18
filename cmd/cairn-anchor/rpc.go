// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/chainhash/v2"
	"github.com/btcsuite/btcd/cmd/internal/cairnnode"
	"github.com/btcsuite/btcd/cmd/internal/merkle"
	"github.com/btcsuite/btcd/txscript/v2"
	"github.com/btcsuite/btcd/wire/v2"
)

// The node client lives in cmd/internal/cairnnode, shared with cairn-dev. What
// stays here is what only an anchor needs: which output to spend, and the two
// proofs a receipt carries.
type rpcClient = cairnnode.Client

func newRPC(host, user, pass string) *rpcClient { return cairnnode.New(host, user, pass) }

// --------------------------------------------------------------- tx helpers

func payToPubKeyHashScript(pkh []byte) ([]byte, error) {
	return txscript.NewScriptBuilder().
		AddOp(txscript.OP_DUP).
		AddOp(txscript.OP_HASH160).
		AddData(pkh).
		AddOp(txscript.OP_EQUALVERIFY).
		AddOp(txscript.OP_CHECKSIG).Script()
}

func hexToHash(s string) (chainhash.Hash, error) {
	h, err := chainhash.NewHashFromStr(s)
	if err != nil {
		return chainhash.Hash{}, err
	}
	return *h, nil
}

// expectedOpReturnScript returns the exact scriptPubKey hex the commitment
// output must carry, so verification can compare bytes instead of parsing asm.
func expectedOpReturnScript(payload []byte) string {
	script, err := txscript.NullDataScript(payload)
	if err != nil {
		return ""
	}
	return hexEncode(script)
}

// carriesPayload reports whether one of the transaction's outputs is an
// OP_RETURN carrying exactly this payload.
func carriesPayload(tx *wire.MsgTx, payload []byte) bool {
	want, err := txscript.NullDataScript(payload)
	if err != nil {
		return false
	}
	for _, out := range tx.TxOut {
		if bytes.Equal(out.PkScript, want) {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------- utxo scanning

// findSpendable returns the single largest output, which is what an anchor
// spends. Scanning is left to the shared walker so that recovery sees
// everything a key owns.
func findSpendable(c *rpcClient, scripts map[string]uint32,
	params *chaincfg.Params, tip int32) ([]cairnnode.Utxo, error) {

	all, err := cairnnode.FindSpendable(c, scripts, params, tip, 0)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, nil
	}
	return all[:1], nil
}

// waitForTx polls until the transaction shows up in a block, returning the block
// hash and height. It deliberately avoids getrawtransaction so the tool works on
// a node without a transaction index.
func waitForTx(c *rpcClient, txid string, startHeight int32) (string, int32, error) {
	deadline := time.Now().Add(30 * time.Minute)
	height := startHeight
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		now, err := c.BlockCount()
		if err != nil {
			return "", 0, err
		}
		for h := height + 1; h <= now; h++ {
			hash, err := c.BlockHash(h)
			if err != nil {
				return "", 0, err
			}
			blk, err := c.BlockVerbose(hash)
			if err != nil {
				return "", 0, err
			}
			for _, tx := range blk.Txs() {
				if tx.Txid == txid {
					return hash, h, nil
				}
			}
		}
		height = now
	}
	return "", 0, fmt.Errorf("transaction %s was not mined within 30 minutes", txid)
}

// txProofFor returns the position of txid inside the block, the merkle branch
// that walks from the txid to the block's root, and the root itself. The branch
// is what lets a reader check the commitment against a header without a node.
func txProofFor(c *rpcClient, blockHash, txid string) (int, [][]byte, []byte, error) {
	blk, err := c.BlockVerbose(blockHash)
	if err != nil {
		return 0, nil, nil, err
	}
	txs := blk.Txs()
	leaves := make([][]byte, len(txs))
	index := -1
	for i, tx := range txs {
		h, err := chainhash.NewHashFromStr(tx.Txid)
		if err != nil {
			return 0, nil, nil, err
		}
		leaves[i] = h[:]
		if tx.Txid == txid {
			index = i
		}
	}
	if index < 0 {
		return 0, nil, nil, fmt.Errorf("transaction %s is not in block %s", txid, blockHash)
	}
	proof, err := merkle.Proof(leaves, index)
	if err != nil {
		return 0, nil, nil, err
	}
	return index, proof, merkle.Root(leaves), nil
}

// containsOpReturn reports whether the output script equals the commitment
// script we expect.
func containsOpReturn(scriptHex, payloadHex string) bool {
	payload, err := hexDecode(payloadHex)
	if err != nil {
		return false
	}
	return strings.EqualFold(scriptHex, expectedOpReturnScript(payload))
}
