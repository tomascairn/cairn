package main

import (
	"fmt"

	"github.com/btcsuite/btcd/chaincfg/v2"
)

func main() {
	for _, p := range []*chaincfg.Params{&chaincfg.MainNetParams, &chaincfg.CairnParams, &chaincfg.CairnTestParams} {
		fmt.Printf("%-12s block=%v  powlimit=%064x  maturity=%d  reduce=%v\n",
			p.Name, p.TargetTimePerBlock, p.PowLimit.Bits(),
			p.CoinbaseMaturity, p.ReduceMinDifficulty)
	}
	fmt.Println("cairn genesis:", chaincfg.CairnParams.GenesisHash.String())
}
