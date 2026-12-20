package engine_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

func TestAllowCircularRegExpSnapshotAndGlobalThis(t *testing.T) {
	ctx := context.Background()

	// 1. Default session still rejects circular object assignment.
	var defOut bytes.Buffer
	defSess := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: &defOut})
	if _, err := defSess.EvalRawContext(ctx, `const a = {}; a.self = a;`); err == nil || !strings.Contains(err.Error(), "contains a circular value") {
		t.Fatalf("default session should reject circular object, got err=%v", err)
	}

	// 2. AllowCircular + DefineGlobalThis + RegExp survive SaveSnapshot/RestoreSnapshot.
	var out1 bytes.Buffer
	s1 := engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout:           &out1,
		DefineGlobalThis: true,
		Limits:           vm.Limits{AllowCircular: true},
	})
	s1.SetGlobal("require", vm.UndefValue())
	s1.SetGlobal("Buffer", vm.UndefValue())
	if _, err := s1.EvalRawContext(ctx, `
		const parent = { name: "root" };
		const child = { name: "leaf", parent };
		parent.child = child;
		globalThis.tree = parent;
		const re = /foo(\d+)/g;
		re.exec("foo12 foo34");
		globalThis.re = re;
		globalThis.reNoFlags = /^hello$/i;
	`); err != nil {
		t.Fatalf("s1 setup failed: %v", err)
	}

	blob, err := s1.SaveSnapshot()
	if err != nil {
		t.Fatalf("SaveSnapshot failed: %v", err)
	}

	var out2 bytes.Buffer
	s2 := engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout:           &out2,
		DefineGlobalThis: true,
		Limits:           vm.Limits{AllowCircular: true},
	})
	if err := s2.RestoreSnapshot(blob); err != nil {
		t.Fatalf("RestoreSnapshot failed: %v", err)
	}
	if _, err := s2.EvalRawContext(ctx, `
		const m = globalThis.re.exec("foo12 foo34");
		console.log([
			globalThis.tree.child.parent.name,
			m ? m[1] : "nil",
			globalThis.re.lastIndex,
			globalThis.reNoFlags.test("HELLO"),
			[1, 2, 3].slice(1).join(":"),
			"hello".slice(1, 4),
			Array.prototype.slice.call(new Uint8Array([4, 5, 6]), 1).join(":"),
			typeof require,
			typeof Buffer,
		].join(","));
	`); err != nil {
		t.Fatalf("s2 eval after RestoreSnapshot failed: %v", err)
	}
	if got, want := strings.TrimSpace(out2.String()), "root,34,11,true,2:3,ell,5:6,undefined,undefined"; got != want {
		t.Fatalf("restored output = %q, want %q", got, want)
	}

	// 3. AllowFunctionConstructors enables `new fn(...)` for non-arrow functions.
	var out3 bytes.Buffer
	s3 := engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout: &out3,
		Limits: vm.Limits{AllowFunctionConstructors: true},
	})
	if _, err := s3.EvalRawContext(ctx, `
		function Box(x) { this.x = x; }
		const b = new Box(42);
		console.log(b.x);
	`); err != nil {
		t.Fatalf("AllowFunctionConstructors failed: %v", err)
	}
	if got, want := strings.TrimSpace(out3.String()), "42"; got != want {
		t.Fatalf("AllowFunctionConstructors output = %q, want %q", got, want)
	}
}
