// Package cairnwallet holds the key derivation and signing shared by the two
// command line tools. It exists so that the rules for turning a seed into a
// spendable output are written once: a second copy of signing code is how wallets
// drift apart.
package cairnwallet

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcec/v2/ecdsa"
	"github.com/btcsuite/btcd/crypto/mldsa"
	"github.com/btcsuite/btcd/txscript/v2"
	"github.com/btcsuite/btcd/wire/v2"
)

// Key is one seed's pair of key pairs at one index.
type Key struct {
	Seed      []byte
	Index     uint32
	ECDSA     *btcec.PrivateKey
	ECDSAPub  []byte
	MLDSAPub  []byte
	MLDSAPriv []byte
}

// FromSeed derives the keys at index zero.
func FromSeed(seed []byte) (*Key, error) {
	return Derive(seed, 0)
}

// Derive returns the key pair belonging to one index of a seed.
//
// Each index is a separate program, which is what lets a wallet pay change to
// itself without reusing an output that has already been spent from. An output
// commits to the hash of both public keys, so spending one publishes those keys;
// paying change to the same program would publish the keys of every other output
// paid to it as well, and link them.
func Derive(seed []byte, index uint32) (*Key, error) {
	if len(seed) != 32 {
		return nil, fmt.Errorf("seed must be 32 bytes, got %d", len(seed))
	}

	// The index is part of the derivation so two indices never produce the same
	// key material, and the two schemes get independent labels so they never
	// share key material even if one is later found to be weaker than believed.
	var label [4]byte
	binary.BigEndian.PutUint32(label[:], index)

	ecSeed := append(append([]byte{}, seed...), []byte("cairn/ecdsa")...)
	ecSeed = append(ecSeed, label[:]...)
	ecLabel := sha256.Sum256(ecSeed)
	ecKey, _ := btcec.PrivKeyFromBytes(ecLabel[:])

	pqSeed := append(append([]byte{}, seed...), []byte("cairn/mldsa")...)
	pqSeed = append(pqSeed, label[:]...)
	pqLabel := sha256.Sum256(pqSeed)
	pub, priv, err := mldsa.KeyFromSeed(pqLabel[:])
	if err != nil {
		return nil, err
	}

	return &Key{
		Seed:      append([]byte{}, seed...),
		Index:     index,
		ECDSA:     ecKey,
		ECDSAPub:  ecKey.PubKey().SerializeCompressed(),
		MLDSAPub:  pub,
		MLDSAPriv: priv,
	}, nil
}

// Script returns the output script that pays to this key.
func (k *Key) Script() ([]byte, error) {
	return txscript.PayToHybridScript(k.ECDSAPub, k.MLDSAPub)
}

// Program returns the 32-byte witness program, which is the script without its
// two-byte prefix.
func (k *Key) Program() ([]byte, error) {
	script, err := k.Script()
	if err != nil {
		return nil, err
	}
	return script[2:], nil
}

// Address returns the bech32m address for this key under the given human-readable
// part.
func (k *Key) Address(hrp string) (string, error) {
	program, err := k.Program()
	if err != nil {
		return "", err
	}
	return txscript.EncodeHybridAddress(hrp, program)
}

// SignHybrid fills in the witness for input idx: an ML-DSA signature, an ECDSA
// signature, and the two public keys, all over the same digest.
func SignHybrid(tx *wire.MsgTx, idx int, prevScript []byte, value int64,
	k *Key) error {

	if !txscript.IsPayToHybridScript(prevScript) {
		return fmt.Errorf("output script is not a witness version 2 program")
	}

	fetcher := txscript.NewCannedPrevOutputFetcher(prevScript, value)
	hash, err := txscript.CalcWitnessSigHash(
		prevScript, txscript.NewTxSigHashes(tx, fetcher), txscript.SigHashAll,
		tx, idx, value,
	)
	if err != nil {
		return err
	}

	ecSig := ecdsa.Sign(k.ECDSA, hash)
	pqSig, err := mldsa.Sign(k.MLDSAPriv, hash)
	if err != nil {
		return err
	}

	tx.TxIn[idx].Witness = txscript.HybridWitness(
		pqSig, ecSig.Serialize(), k.ECDSAPub, k.MLDSAPub,
	)
	return nil
}

// Verify runs the transaction through the same engine the node uses, so a tool
// that prints a transaction has checked it first.
func Verify(tx *wire.MsgTx, idx int, prevScript []byte, value int64) error {
	fetcher := txscript.NewCannedPrevOutputFetcher(prevScript, value)
	vm, err := txscript.NewEngine(
		prevScript, tx, idx, txscript.StandardVerifyFlags, nil,
		txscript.NewTxSigHashes(tx, fetcher), value, fetcher,
	)
	if err != nil {
		return err
	}
	return vm.Execute()
}
