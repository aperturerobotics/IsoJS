package compiler_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/compiler"
)

func TestCompileErrorInterfaceAndFields(t *testing.T) {
	// Verify *CompileError satisfies the standard error interface and handles nil receivers.
	var nilErr *compiler.CompileError
	if nilErr.Error() != "" {
		t.Fatalf("nil CompileError.Error() = %q, want empty", nilErr.Error())
	}

	off := uint32(7)
	ce := &compiler.CompileError{
		Kind:    compiler.DiagnosticParseError,
		Message: "SyntaxError: bad token",
		Offset:  &off,
	}
	var asErr error = ce
	if asErr.Error() != "SyntaxError: bad token" {
		t.Fatalf("error.Error() = %q, want %q", asErr.Error(), "SyntaxError: bad token")
	}
	if ce.Kind.String() != "ParseError" {
		t.Fatalf("Kind.String() = %q, want ParseError", ce.Kind.String())
	}
	if ce.Offset == nil || *ce.Offset != 7 {
		t.Fatalf("Offset = %v, want 7", ce.Offset)
	}
}

func TestCompileErrorFidelity(t *testing.T) {
	// Verify empty source, export rejection, JS vs TS decorators, sync module await/for-await,
	// regex flag validation, and nesting depth limits.
	atoms := compiler.NewStrings()

	// Empty source -> ParseError with nil offset.
	if _, err := compiler.Compile("  \t\n ", false, atoms); err == nil ||
		err.Kind != compiler.DiagnosticParseError ||
		err.Message != "Code cannot be empty." ||
		err.Offset != nil {
		t.Fatalf("empty source: got %+v", err)
	}

	// Runtime export -> ParseError with exact guidance message.
	if _, err := compiler.Compile("export const x = 1;", false, atoms); err == nil ||
		err.Kind != compiler.DiagnosticParseError ||
		err.Message != "SyntaxError: Exports aren't available. Return the result instead." ||
		err.Offset == nil || *err.Offset != 0 {
		t.Fatalf("export statement: got %+v", err)
	}

	// Decorator in JS mode -> ParseError naming decorators as refused.
	if _, err := compiler.Compile("@dec class A {}", false, atoms); err == nil ||
		err.Kind != compiler.DiagnosticParseError ||
		err.Message != "SyntaxError: Decorators are not supported." ||
		err.Offset == nil || *err.Offset != 0 {
		t.Fatalf("JS decorator: got %+v", err)
	}

	// Decorator in TS mode -> UnsupportedSyntax.
	if _, err := compiler.Compile("@dec class A {}", true, atoms); err == nil ||
		err.Kind != compiler.DiagnosticUnsupportedSyntax ||
		!strings.Contains(err.Message, "Decorators are not supported") ||
		err.Offset == nil || *err.Offset != 0 {
		t.Fatalf("TS decorator: got %+v", err)
	}

	// Sync module top-level await -> ParseError with sync module message.
	if _, err := compiler.CompileModule("const x = await fetch();", false, atoms); err == nil ||
		err.Kind != compiler.DiagnosticParseError ||
		err.Message != "SyntaxError: Top-level `await` is not supported in synchronous modules." ||
		err.Offset == nil {
		t.Fatalf("sync module top-level await: got %+v", err)
	}

	// Sync module top-level for-await -> ParseError with sync module message.
	if _, err := compiler.CompileModule("for await (const y of xs) {}", false, atoms); err == nil ||
		err.Kind != compiler.DiagnosticParseError ||
		err.Message != "SyntaxError: Top-level `for await` is not supported in synchronous modules." ||
		err.Offset == nil {
		t.Fatalf("sync module top-level for-await: got %+v", err)
	}

	// Invalid regular expression flags (unknown, duplicate, mutually exclusive u+v).
	const hint = ". Code must be plain JavaScript written as a program body."
	for _, tc := range []struct {
		src  string
		want string
		off  uint32
	}{
		{"return /abc/z;", "SyntaxError: Invalid regular expression flag" + hint, 8},
		{"return /abc/gg;", "SyntaxError: Duplicate regular expression flag" + hint, 8},
		{"return /abc/uv;", "SyntaxError: The 'u' and 'v' regular expression flags cannot be enabled at the same time" + hint, 7},
	} {
		_, err := compiler.Compile(tc.src, false, atoms)
		if err == nil || err.Kind != compiler.DiagnosticParseError ||
			err.Message != tc.want || err.Offset == nil || *err.Offset != tc.off {
			t.Fatalf("regex %q: got %+v, want %q at %d", tc.src, err, tc.want, tc.off)
		}
	}

	// Unterminated regular expression ending with backslash or escaped newline.
	for _, src := range []string{"return /abc\\", "return /abc\\\n/;"} {
		_, err := compiler.Compile(src, false, atoms)
		if err == nil || err.Kind != compiler.DiagnosticParseError ||
			!strings.Contains(err.Message, "Unterminated regular expression") {
			t.Fatalf("unterminated regex %q: got %+v", src, err)
		}
	}

	// Nesting depth past MaxNesting -> ParseError with exact depth message.
	deep := strings.Repeat("{", compiler.MaxNesting+5) + strings.Repeat("}", compiler.MaxNesting+5)
	_, err := compiler.Compile(deep, false, atoms)
	wantDeep := fmt.Sprintf("SyntaxError: Program is nested more than %d levels deep.", compiler.MaxNesting)
	if err == nil || err.Kind != compiler.DiagnosticParseError || err.Message != wantDeep || err.Offset == nil {
		t.Fatalf("deep nesting: got %+v, want %q", err, wantDeep)
	}
}

func TestBlackBoxCompileEntryPoints(t *testing.T) {
	// Exercise Compile, CompileModule, and CompileInternal from an external package.
	atoms := compiler.NewStrings()

	prog, err := compiler.Compile("const x = 1 + 2; return x;", false, atoms)
	if err != nil || prog == nil || len(prog.Protos) == 0 {
		t.Fatalf("Compile failed: prog=%v err=%v", prog, err)
	}

	mod, err := compiler.CompileModule("return 42;", false, atoms)
	if err != nil || mod == nil || !mod.Protos[0].IsModuleEntry || mod.Protos[0].IsAsync {
		t.Fatalf("CompileModule failed: mod=%v err=%v", mod, err)
	}

	internal, err := compiler.CompileInternal("function f(a) { return $Call(a, null, 1); }", atoms)
	if err != nil || internal == nil || len(internal.Protos) < 2 {
		t.Fatalf("CompileInternal failed: internal=%v err=%v", internal, err)
	}
}
