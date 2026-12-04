package main

import (
	"fmt"

	"github.com/btcsuite/btcd/blockchain"
	"github.com/btcsuite/btcd/chaincfg/v2"
)

func main() {
	const perCoin = 100_000_000
	var total int64
	targets := map[int32]bool{
		1: true, 210_000: true, 420_000: true, 1_000_000: true,
		1_351_928: true, 1_771_915: true, 2_100_000: true,
		5_256_000: true, 10_512_000: true,
	}
	var crossedAt int32 = -1
	for h := int32(0); h <= 10_512_000; h++ {
		total += blockchain.CalcBlockSubsidy(h, &chaincfg.CairnParams)
		if crossedAt < 0 && total > 21_000_000*perCoin {
			crossedAt = h
		}
		if targets[h] {
			sub := blockchain.CalcBlockSubsidy(h, &chaincfg.CairnParams)
			fmt.Printf("h=%-9d subsidy=%.8f cumulative=%-10d share=%.2f%%\n",
				h, float64(sub)/perCoin, total,
				float64(total)/float64(21_000_000*perCoin)*100)
		}
	}
	fmt.Printf("\nfirst height above 21,000,000 CRN: %d\n", crossedAt)
	fmt.Printf("blocks per year at 10s (devnet): %.0f\n", 365.25*24*3600/10)
	fmt.Printf("blocks per year at 10m (mainnet): %.0f\n", 365.25*24*3600/600)
}
