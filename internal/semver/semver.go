// Package semver compares tamx release versions: MAJOR.MINOR.PATCH with an optional
// "v" prefix and pre-release suffix ("0.3.0-rc1"). Anything else, such as "dev" builds,
// is not a version and compares to nothing.
package semver

import (
	"regexp"
	"strconv"
	"strings"
)

// versionRe is a release version; numbers have no leading zeros, the suffix is [0-9A-Za-z.-].
var versionRe = regexp.MustCompile(`^v?(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(?:-([0-9A-Za-z.-]+))?$`)

type version struct {
	nums [3]int
	pre  string
}

// maxLen caps a version: the text comes from servers and is shown to the user and the agent.
const maxLen = 64

func parse(s string) (version, bool) {
	if len(s) > maxLen {
		return version{}, false
	}
	m := versionRe.FindStringSubmatch(s)
	if m == nil {
		return version{}, false
	}
	var v version
	for i := range v.nums {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return version{}, false
		}
		v.nums[i] = n
	}
	v.pre = m[4]
	return v, true
}

// Valid reports whether s is a release version.
func Valid(s string) bool {
	_, ok := parse(s)
	return ok
}

// Compare returns -1, 0 or 1 as a is older than, equal to or newer than b; ok is false when
// either is not a release version. A pre-release is older than its release; pre-release
// suffixes compare as strings.
func Compare(a, b string) (cmp int, ok bool) {
	va, okA := parse(a)
	vb, okB := parse(b)
	if !okA || !okB {
		return 0, false
	}
	for i := range va.nums {
		if va.nums[i] != vb.nums[i] {
			return sign(va.nums[i] - vb.nums[i]), true
		}
	}
	switch {
	case va.pre == vb.pre:
		return 0, true
	case va.pre == "":
		return 1, true
	case vb.pre == "":
		return -1, true
	}
	return strings.Compare(va.pre, vb.pre), true
}

func sign(n int) int {
	if n < 0 {
		return -1
	}
	return 1
}
