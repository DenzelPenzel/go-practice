package main

import (
	"errors"
	"math/big"
)

var (
	ErrInvalidInput = errors.New("price and quantity must be positive")
	ErrOverflow     = errors.New("reserve does not fit in int64")
)

// btc buy $60 000.01 × 0.5 BTC = $30 000.005
// That is $30,000 and half a cent
// We can only reserve whole cents: $30,000.01
// Function output: 3_000_001
func reserveCents(priceCents, quantitySats int64) (int64, error) {
	if priceCents <= 0 || quantitySats <= 0 {
		return 0, ErrInvalidInput
	}

	var product, cents, remainder big.Int

	// multi input numbers
	product.Mul(
		big.NewInt(priceCents),
		big.NewInt(quantitySats),
	)

	// convert count of sat in BTC
	// reserve in cents = price in cents per BTC × number of satoshis / 100_000_000
	// 300_000_050_000_000 / 100_000_000
	// cents     = 3_000_000
	// remainder = 50_000_000
	cents.QuoRem(
		&product,
		big.NewInt(100_000_000),
		&remainder,
	)

	// if there is a remainder, add one cent
	if remainder.Sign() != 0 {
		cents.Add(&cents, big.NewInt(1))
	}

	if !cents.IsInt64() {
		return 0, ErrOverflow
	}

	return cents.Int64(), nil
}

func main() {

}
