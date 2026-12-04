package main

import (
	"fmt"
	"strconv"
	"strings"
)

// semver is enough of a version to check the ranges the mod API returns.
// A bare changelist such as 520140 is major 520140, minor 0, patch 0, which is
// how the ficsit-cli resolver compares game_version to the shipping Changelist.
type semver struct {
	major int
	minor int
	patch int
	raw   string
}

func parseSemver(raw string) (semver, error) {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if raw == "" {
		return semver{}, fmt.Errorf("empty version")
	}
	main, _, _ := strings.Cut(raw, "+")
	num, pre, _ := strings.Cut(main, "-")
	if pre != "" {
		return semver{}, fmt.Errorf("prerelease %q is not used for the game build check", raw)
	}
	parts := strings.Split(num, ".")
	if len(parts) > 3 {
		return semver{}, fmt.Errorf("invalid version %q", raw)
	}
	nums := [3]int{}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || (len(part) > 1 && part[0] == '0') {
			return semver{}, fmt.Errorf("invalid version %q", raw)
		}
		nums[i] = n
	}
	return semver{major: nums[0], minor: nums[1], patch: nums[2], raw: raw}, nil
}

func (v semver) compare(other semver) int {
	if v.major != other.major {
		return cmpInt(v.major, other.major)
	}
	if v.minor != other.minor {
		return cmpInt(v.minor, other.minor)
	}
	return cmpInt(v.patch, other.patch)
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func (v semver) bumpMajor() semver {
	return semver{major: v.major + 1}
}

func (v semver) bumpMinor() semver {
	return semver{major: v.major, minor: v.minor + 1}
}

func (v semver) bumpPatch() semver {
	return semver{major: v.major, minor: v.minor, patch: v.patch + 1}
}

// satisfies reports whether version matches a constraint string of the kind
// the API puts in game_version and dependency condition: comparisons, an exact
// version, ^, ~, space-separated AND, and || OR. An empty constraint matches.
func satisfies(constraint string, version semver) (bool, error) {
	constraint = strings.TrimSpace(constraint)
	if constraint == "" || constraint == "*" {
		return true, nil
	}
	for _, or := range strings.Split(constraint, "||") {
		ok, err := satisfiesAnd(or, version)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

func satisfiesAnd(expr string, version semver) (bool, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return false, fmt.Errorf("empty range")
	}
	for _, part := range strings.Fields(expr) {
		ok, err := satisfiesOne(part, version)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

func satisfiesOne(part string, version semver) (bool, error) {
	switch {
	case part == "*":
		return true, nil
	case strings.HasPrefix(part, ">="):
		bound, err := parseSemver(part[2:])
		if err != nil {
			return false, err
		}
		return version.compare(bound) >= 0, nil
	case strings.HasPrefix(part, "<="):
		bound, err := parseSemver(part[2:])
		if err != nil {
			return false, err
		}
		return version.compare(bound) <= 0, nil
	case strings.HasPrefix(part, ">"):
		bound, err := parseSemver(part[1:])
		if err != nil {
			return false, err
		}
		return version.compare(bound) > 0, nil
	case strings.HasPrefix(part, "<"):
		bound, err := parseSemver(part[1:])
		if err != nil {
			return false, err
		}
		return version.compare(bound) < 0, nil
	case strings.HasPrefix(part, "="):
		bound, err := parseSemver(part[1:])
		if err != nil {
			return false, err
		}
		return version.compare(bound) == 0, nil
	case strings.HasPrefix(part, "^"):
		return satisfiesCaret(part[1:], version)
	case strings.HasPrefix(part, "~"):
		return satisfiesTilde(part[1:], version)
	default:
		bound, err := parseSemver(part)
		if err != nil {
			return false, err
		}
		return version.compare(bound) == 0, nil
	}
}

func satisfiesCaret(raw string, version semver) (bool, error) {
	lower, err := parseSemver(raw)
	if err != nil {
		return false, err
	}
	var upper semver
	switch {
	case lower.major != 0:
		upper = lower.bumpMajor()
	case lower.minor != 0:
		upper = lower.bumpMinor()
	default:
		upper = lower.bumpPatch()
	}
	return version.compare(lower) >= 0 && version.compare(upper) < 0, nil
}

func satisfiesTilde(raw string, version semver) (bool, error) {
	lower, err := parseSemver(raw)
	if err != nil {
		return false, err
	}
	upper := lower.bumpMinor()
	return version.compare(lower) >= 0 && version.compare(upper) < 0, nil
}
