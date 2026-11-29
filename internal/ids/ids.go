// Package ids generates sortable, portable identifiers (ULIDs stored as TEXT).
package ids

import (
	"crypto/rand"

	"github.com/oklog/ulid/v2"
)

// Ids made in the same millisecond still sort in order, but each adds up to 2^48 from crypto/rand to the last, so
// one id doesn't give the next (ulid.Make adds less than 2^32 from math/rand).
var entropy = &ulid.LockedMonotonicReader{MonotonicReader: ulid.Monotonic(rand.Reader, 1<<48)}

func New() string {
	id, err := ulid.New(ulid.Now(), entropy)
	if err != nil { // the millisecond's entropy overflowed: start afresh, giving up the order within it
		id = ulid.MustNew(ulid.Now(), rand.Reader)
	}
	return id.String()
}
