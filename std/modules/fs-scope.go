package modules

import (
	"path/filepath"
	"slices"
	"strings"
)

// FsScope controls which file system paths a loader may read.
type FsScope struct {
	restricted bool
	roots      []string
}

// IsRestricted reports whether the scope confines paths to its roots.
func (s FsScope) IsRestricted() bool {
	return s.restricted
}

// Roots returns a copy of the directories a restricted scope allows.
func (s FsScope) Roots() []string {
	return slices.Clone(s.roots)
}

// resolveRead resolves raw against cwd and, for a restricted scope, checks that the path, after following
// every symbolic link, stays inside one of the roots.
func (s FsScope) resolveRead(cwd, raw string) (string, error) {
	// Return the path unchecked when the scope is unrestricted, and refuse a path
	// containing a NUL byte otherwise.
	if !s.restricted {
		if filepath.IsAbs(raw) {
			return filepath.Clean(raw), nil
		}
		return filepath.Join(cwd, raw), nil
	}
	if strings.IndexByte(raw, 0) >= 0 {
		return "", scopeDenied(raw)
	}

	// Canonicalize the roots loosely so a root that does not exist yet still scopes its descendants.
	roots := s.canonicalRoots()
	if len(roots) == 0 {
		return "", scopeDenied(raw)
	}

	// Join lexically, then follow links so neither ".." nor a link can leave the roots.
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		return "", scopeDenied(raw)
	}
	candidate := raw
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(absCwd, raw)
	}
	candidate = filepath.Clean(candidate)
	resolved, ok := followLinks(candidate, 0)
	if !ok || !underAnyRoot(roots, resolved) {
		return "", scopeDenied(raw)
	}
	return candidate, nil
}

// canonicalRoots returns the scope's roots with their existing prefixes resolved through symbolic links.
func (s FsScope) canonicalRoots() []string {
	roots := make([]string, 0, len(s.roots))
	for _, root := range s.roots {
		if canonical, ok := canonicalizeLoose(root); ok {
			roots = append(roots, canonical)
		}
	}
	return roots
}
