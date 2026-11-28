// Package loadgen holds the pieces of the load generator (cmd/loadgen) that
// can be tested without a receiver: the open-loop scheduler, percentiles, the
// SQL that reads results back, worker process handling and result lines.
package loadgen

import (
	"math"
	"sort"
	"time"
)

// NearestRank returns the p-th percentile (0 < p <= 100) of values by the
// nearest-rank method: the value at 1-based rank ceil(p/100 * n) of the sorted
// list. It always returns one of the inputs (no interpolation), the same
// definition Postgres percentile_disc uses, so client and DB numbers are
// comparable. ok is false for empty input or p outside (0, 100].
//
// p*n is computed before the division by 100: for whole-number p it is exact,
// and a correctly rounded exact quotient cannot land just above an integer
// (0.07*100 is 7.000000000000001 in floating point, which ceil would turn
// into rank 8).
func NearestRank(values []time.Duration, p float64) (time.Duration, bool) {
	n := len(values)
	if n == 0 || !(p > 0 && p <= 100) {
		return 0, false
	}
	sorted := append([]time.Duration(nil), values...) // never reorder the caller's slice
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	rank := int(math.Ceil(p * float64(n) / 100))
	if rank < 1 {
		rank = 1
	}
	if rank > n {
		rank = n
	}
	return sorted[rank-1], true
}
