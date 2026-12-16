package regex

import (
	"encoding/binary"
	"hash/fnv"
	"strings"
	"testing"
	"unicode"
)

// TestStdPropsMatchRegress holds every property set regex/stdprops.go derives
// from the unicode package to the digest of regress's intervals for the same
// name, so a Go release with a different Unicode version fails here rather
// than silently diverging from psychoscript.
func TestStdPropsMatchRegress(t *testing.T) {
	resolve := map[string]func(string) (cpSet, bool){
		"gc":  stdCategory,
		"sc":  stdScript,
		"bin": stdBinary,
	}
	for key, want := range stdDigests {
		kind, name, _ := strings.Cut(key, ":")
		s, ok := resolve[kind](name)
		if !ok {
			t.Errorf("%s: not resolved", key)
			continue
		}
		if got := setDigest(s); got != want {
			t.Errorf("%s: digest %#016x, regress %#016x", key, got, want)
		}
	}
}

// setDigest returns the FNV-64a digest of s's intervals as regex/gentables
// computes it.
func setDigest(s cpSet) uint64 {
	h := fnv.New64a()
	var b [4]byte
	for _, iv := range s.ivs {
		binary.LittleEndian.PutUint32(b[:], iv.first)
		h.Write(b[:])
		binary.LittleEndian.PutUint32(b[:], iv.last)
		h.Write(b[:])
	}
	return h.Sum64()
}

// TestStdPropsAcceptOnlyRegressNames checks that every name the unicode
// package could answer is one regress accepts, so no pattern regress rejects
// compiles here.
func TestStdPropsAcceptOnlyRegressNames(t *testing.T) {
	check := func(kind string, names []string, resolve func(string) (cpSet, bool)) {
		for _, name := range names {
			if _, ok := resolve(name); !ok {
				continue
			}
			if _, ok := stdDigests[kind+":"+name]; !ok {
				t.Errorf("%s:%s resolves but regress rejects it", kind, name)
			}
		}
	}
	var gc, sc, bin []string
	for name := range unicode.Categories {
		gc = append(gc, name)
	}
	for name := range unicode.CategoryAliases {
		gc = append(gc, name)
	}
	for name := range unicode.Scripts {
		sc = append(sc, name)
	}
	for _, e := range scriptAliases {
		sc = append(sc, e.Key)
	}
	for name := range unicode.Properties {
		bin = append(bin, name)
	}
	for _, e := range binaryAliases {
		bin = append(bin, e.Key)
	}
	check("gc", gc, stdCategory)
	check("sc", append(sc, "Unknown"), stdScript)
	check("bin", bin, stdBinary)
	if len(stdDigests) < 490 {
		t.Fatalf("stdDigests holds %d names", len(stdDigests))
	}
}
