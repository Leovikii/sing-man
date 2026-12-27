package release

import (
	"strconv"
	"strings"
)

func Compare(left, right string) int {
	if left == right {
		return 0
	}
	core := func(value string) ([]string, string) {
		base, pre, _ := strings.Cut(value, "-")
		return strings.Split(base, "."), pre
	}
	a, aPre := core(left)
	b, bPre := core(right)
	if len(a) != 3 || len(b) != 3 {
		return strings.Compare(left, right)
	}
	for i := range a {
		if order := comparePart(a[i], b[i]); order != 0 {
			return order
		}
	}
	if aPre == "" && bPre != "" {
		return 1
	}
	if bPre == "" && aPre != "" {
		return -1
	}
	a = strings.Split(aPre, ".")
	b = strings.Split(bPre, ".")
	for i := 0; i < len(a) && i < len(b); i++ {
		if order := comparePart(a[i], b[i]); order != 0 {
			return order
		}
	}
	return len(a) - len(b)
}

func comparePart(left, right string) int {
	a, aErr := strconv.ParseUint(left, 10, 64)
	b, bErr := strconv.ParseUint(right, 10, 64)
	switch {
	case aErr == nil && bErr == nil:
		if a == b {
			return 0
		}
		if a < b {
			return -1
		}
		return 1
	case aErr == nil:
		return -1
	case bErr == nil:
		return 1
	default:
		return strings.Compare(left, right)
	}
}
