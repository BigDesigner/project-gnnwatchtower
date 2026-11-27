package version

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Version holds the application version, either injected at build time via
// -ldflags="-X 'gnnwatchtower/internal/version.Version=...'" or read from the VERSION file.
var Version string

// Get returns the single source of truth version for GNNwatchtower server & agent.
func Get() string {
	if Version != "" {
		return Version
	}

	candidates := []string{
		"VERSION",
		"VERSIYON",
		"../VERSION",
		"../../VERSION",
		"../../../VERSION",
		"/opt/gnnwatchtower/VERSION",
		"/opt/gnnwatchtower-agent/VERSION",
	}

	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "VERSION"),
			filepath.Join(dir, "VERSIYON"),
			filepath.Join(dir, "..", "VERSION"),
			filepath.Join(dir, "bin", "VERSION"),
		)
	}

	for _, p := range candidates {
		if data, err := os.ReadFile(p); err == nil {
			v := strings.TrimSpace(string(data))
			if v != "" {
				Version = v
				return Version
			}
		}
	}

	return "0.4.14"
}

// Normalize strips surrounding whitespace and a leading "v"/"V" prefix.
func Normalize(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 0 && (v[0] == 'v' || v[0] == 'V') {
		v = strings.TrimSpace(v[1:])
	}
	return v
}

// Compare compares two normalized dot-separated numeric versions.
// It returns -1, 0, or 1 with ok=true when both versions are numeric semver strings.
func Compare(a, b string) (int, bool) {
	na, nb := Normalize(a), Normalize(b)
	if na == "" || nb == "" {
		return 0, false
	}
	pa := strings.Split(na, ".")
	pb := strings.Split(nb, ".")
	maxLen := len(pa)
	if len(pb) > maxLen {
		maxLen = len(pb)
	}
	for i := 0; i < maxLen; i++ {
		var va, vb int
		var err error
		if i < len(pa) {
			va, err = strconv.Atoi(pa[i])
			if err != nil || va < 0 {
				return 0, false
			}
		}
		if i < len(pb) {
			vb, err = strconv.Atoi(pb[i])
			if err != nil || vb < 0 {
				return 0, false
			}
		}
		if va < vb {
			return -1, true
		}
		if va > vb {
			return 1, true
		}
	}
	return 0, true
}

// IsUpToDate reports whether current is equal to or newer than target.
func IsUpToDate(current, target string) bool {
	c := Normalize(current)
	t := Normalize(target)
	if c == "" || t == "" || strings.EqualFold(c, "unknown") || c == "?" {
		return false
	}
	if cmp, ok := Compare(c, t); ok {
		return cmp >= 0
	}
	return c == t
}
