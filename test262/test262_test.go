package test262_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/aperturerobotics/isojs/test262"
)

func TestParseFrontmatterFull(t *testing.T) {
	// Parse a complete Test262 frontmatter block with inline and block lists plus negative section.
	src := "// Copyright\n" +
		"/*---\n" +
		"description: \"Async module syntax check\"\n" +
		"info: |\n" +
		"esid: sec-async-functions\n" +
		"es5id: 15.1.1\n" +
		"es6id: 25.4.1\n" +
		"includes: [assert.js, sta.js]\n" +
		"flags:\n" +
		"  - onlyStrict\n" +
		"  - async\n" +
		"  - module\n" +
		"features:\n" +
		"  - \"top-level-await\"\n" +
		"  - 'BigInt'\n" +
		"negative:\n" +
		"  phase: parse\n" +
		"  type: SyntaxError\n" +
		"---*/\n" +
		"export default 42;\n"

	meta, err := test262.ParseFrontmatter(src)
	if err != nil {
		t.Fatalf("ParseFrontmatter() unexpected error: %v", err)
	}

	if meta.Description != "Async module syntax check" {
		t.Errorf("Description = %q, want %q", meta.Description, "Async module syntax check")
	}
	if meta.Esid != "sec-async-functions" || meta.Es5id != "15.1.1" || meta.Es6id != "25.4.1" {
		t.Errorf("unexpected spec IDs: esid=%q es5id=%q es6id=%q", meta.Esid, meta.Es5id, meta.Es6id)
	}
	if !slices.Equal(meta.Includes, []string{"assert.js", "sta.js"}) {
		t.Errorf("Includes = %v, want [assert.js sta.js]", meta.Includes)
	}
	if !slices.Equal(meta.Flags, []string{"onlyStrict", "async", "module"}) {
		t.Errorf("Flags = %v, want [onlyStrict async module]", meta.Flags)
	}
	if !slices.Equal(meta.Features, []string{"top-level-await", "BigInt"}) {
		t.Errorf("Features = %v, want [top-level-await BigInt]", meta.Features)
	}
	if meta.Negative == nil || meta.Negative.Phase != "parse" || meta.Negative.Type != "SyntaxError" {
		t.Errorf("Negative = %+v, want {Phase:parse Type:SyntaxError}", meta.Negative)
	}
	if !meta.RequiresStrict() || !meta.IsAsync() || !meta.IsModule() {
		t.Errorf("flag helpers mismatch: strict=%v async=%v module=%v", meta.RequiresStrict(), meta.IsAsync(), meta.IsModule())
	}
	if meta.HasFlag("noStrict") {
		t.Error("HasFlag(noStrict) = true, want false")
	}
}

func TestParseFrontmatterMissing(t *testing.T) {
	// Verify missing start or end delimiters return ErrMissingFrontmatter.
	cases := []string{
		"const x = 1;",
		"/*--- description: unclosed",
	}
	for _, src := range cases {
		if _, err := test262.ParseFrontmatter(src); !errors.Is(err, test262.ErrMissingFrontmatter) {
			t.Errorf("ParseFrontmatter(%q) err = %v, want ErrMissingFrontmatter", src, err)
		}
	}
}

func TestParseFrontmatterEmptyListAndComments(t *testing.T) {
	// Verify comments and empty inline lists are ignored cleanly.
	src := "/*---\n" +
		"# comment line\n" +
		"description: simple test\n" +
		"includes: []\n" +
		"flags: [raw]\n" +
		"---*/\n"

	meta, err := test262.ParseFrontmatter(src)
	if err != nil {
		t.Fatalf("ParseFrontmatter() unexpected error: %v", err)
	}
	if meta.Description != "simple test" {
		t.Errorf("Description = %q, want %q", meta.Description, "simple test")
	}
	if len(meta.Includes) != 0 {
		t.Errorf("Includes = %v, want empty", meta.Includes)
	}
	if !meta.HasFlag("raw") || meta.IsAsync() || meta.IsModule() || meta.RequiresStrict() {
		t.Errorf("unexpected flags: %v", meta.Flags)
	}
	if meta.Negative != nil {
		t.Errorf("Negative = %+v, want nil", meta.Negative)
	}
}
