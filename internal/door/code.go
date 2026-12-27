package door

import (
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"math/big"

	"serifu/internal/qr"
)

// digits are six, for whoever can't scan.
func digits() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err) // crypto/rand never fails
	}
	return fmt.Sprintf("%06d", n)
}

// same compares in the same time whatever is wrong. Nothing is never the same.
func same(got, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func encode(url string) ([]string, error) { return qr.Encode(url) }
