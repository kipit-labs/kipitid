package ids

import (
	"math/big"
	"testing"

	"github.com/oklog/ulid/v2"
)

// Knowing an id doesn't give the next one made in the same millisecond (ulid.Make adds less than 2^32 to the last).
func TestNewIsUnpredictable(t *testing.T) {
	for range 1000 {
		a, b := ulid.MustParse(New()), ulid.MustParse(New())
		if a.Time() != b.Time() {
			continue
		}
		ea, eb := a.Entropy(), b.Entropy()
		diff := new(big.Int).Sub(new(big.Int).SetBytes(eb), new(big.Int).SetBytes(ea))
		if diff.Sign() <= 0 || diff.BitLen() <= 32 {
			t.Fatalf("%s then %s: the second is the first plus %s", a, b, diff)
		}
		return
	}
	t.Skip("no two ids in the same millisecond")
}
