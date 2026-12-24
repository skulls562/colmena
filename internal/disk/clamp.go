package disk

import "math"

func clamp(n uint64) int64 { return int64(min(n, math.MaxInt64)) }
