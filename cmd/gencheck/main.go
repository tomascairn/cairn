package main

import (
	"fmt"

	"github.com/btcsuite/btcd/blockchain"
	"github.com/btcsuite/btcd/chaincfg/v2"
)

func main() {
	p := chaincfg.CairnParams
	b := p.GenesisBlock
	h := b.Header.BlockHash()
	fmt.Println("computed hash :", h.String())
	fmt.Println("declared hash :", p.GenesisHash.String())
	fmt.Println("match         :", h.IsEqual(p.GenesisHash))
	cb := b.Transactions[0]
	cbHash := cb.TxHash()
	fmt.Println("merkle match  :", cbHash.IsEqual(&b.Header.MerkleRoot))
	target := blockchain.CompactToBig(b.Header.Bits)
	fmt.Println("below target  :", blockchain.HashToBig(&h).Cmp(target) <= 0)
	fmt.Printf("output script : %x\n", cb.TxOut[0].PkScript)
}
