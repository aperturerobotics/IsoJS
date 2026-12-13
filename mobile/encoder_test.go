package mobile

import (
	"strings"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/core"
)

// testPosts is an EncodePosts with the default behavior but Post, which records each message.
type testPosts struct {
	BaseEncodePosts
	posted []core.HostValue
}

// Post records message and hands it to the app as its JSON.
func (p *testPosts) Post(message core.HostValue, _ time.Time) ([][]byte, core.HostValue, *Reject) {
	p.posted = append(p.posted, message)
	return [][]byte{[]byte(core.Data{Value: message}.ToJSONString())}, core.Undefined(), nil
}

func TestRejectVariants(t *testing.T) {
	failure := core.Failure{Kind: "QuotaError", Message: "too big"}
	cases := []struct {
		name   string
		reject *Reject
		kind   RejectKind
		reason string
	}{
		{"failure", FailureReject(failure), RejectFailure, "too big"},
		{"function", FunctionReject(2), RejectFunction, "argument 2 contains a function"},
		{"throw error", ThrowReject(core.LocatedError("RangeError", "out of range")), RejectThrow, "RangeError: out of range"},
		{"end", EndReject(core.Failure{Kind: "Fatal", Message: "stop"}), RejectEnd, "stop"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.reject.Kind != tc.kind {
				t.Fatalf("kind = %v, want %v", tc.reject.Kind, tc.kind)
			}
			if got := tc.reject.Reason(); got != tc.reason {
				t.Fatalf("Reason() = %q, want %q", got, tc.reason)
			}
			if tc.reject.Error() != tc.reason {
				t.Fatalf("Error() = %q, want %q", tc.reject.Error(), tc.reason)
			}
		})
	}

	// Each constructor keeps what its variant carries.
	if r := FailureReject(failure); r.Failure != failure {
		t.Fatalf("FailureReject lost its failure: %+v", r)
	}
	if r := FunctionReject(3); r.Arg != 3 {
		t.Fatalf("FunctionReject lost its argument: %+v", r)
	}
	if r := ThrowReject(core.StringValue("caught")); r.Value.Str != "caught" {
		t.Fatalf("ThrowReject lost its value: %+v", r)
	}
	if r := EndReject(failure); r.Failure != failure {
		t.Fatalf("EndReject lost its failure: %+v", r)
	}
}

func TestMarked(t *testing.T) {
	marker := core.MarkedFunctionValue(1)
	cases := []struct {
		name  string
		value core.HostValue
		want  bool
	}{
		{"marker", marker, true},
		{"string", core.StringValue("x"), false},
		{"null", core.Null(), false},
		{"empty array", core.ArrayValue(nil), false},
		{"array of plain values", core.ArrayValue([]core.HostValue{core.NumberValue(1), core.BoolValue(true)}), false},
		{"array holding a marker", core.ArrayValue([]core.HostValue{core.NumberValue(1), marker}), true},
		{"nested array holding a marker", core.ArrayValue([]core.HostValue{core.ArrayValue([]core.HostValue{marker})}), true},
		{"object of plain values", core.ObjectValue(core.HostField{Key: "a", Value: core.NumberValue(1)}), false},
		{"object holding a marker", core.ObjectValue(core.HostField{Key: "f", Value: marker}), true},
		{"object nested in array", core.ArrayValue([]core.HostValue{
			core.ObjectValue(core.HostField{Key: "deep", Value: core.ArrayValue([]core.HostValue{marker})}),
		}), true},
		{"array nested in object without marker", core.ObjectValue(core.HostField{
			Key: "list", Value: core.ArrayValue([]core.HostValue{core.StringValue("x")}),
		}), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := marked(tc.value); got != tc.want {
				t.Fatalf("marked() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestThrownThrow(t *testing.T) {
	var thrown Thrown

	// A RejectEnd is not thrown.
	if _, ok := thrown.Throw(*EndReject(core.Failure{Kind: "Fatal", Message: "stop"}), "emit"); ok {
		t.Fatal("RejectEnd must not be thrown")
	}

	// A RejectThrow throws its value as it is.
	v, ok := thrown.Throw(*ThrowReject(core.StringValue("caught")), "emit")
	if !ok || v.Kind != core.KindString || v.Str != "caught" {
		t.Fatalf("RejectThrow threw %+v (%v)", v, ok)
	}

	// A RejectFunction throws the located TypeError naming the argument and the call.
	v, ok = thrown.Throw(*FunctionReject(2), "emit")
	want := "Argument 2 to emit contains a function, which cannot be passed to the host."
	if !ok || v.Kind != core.KindError || v.ErrKind != "TypeError" || v.ErrMsg != want || !v.Located {
		t.Fatalf("RejectFunction threw %+v", v)
	}

	// A RejectFailure throws a located Error and names the run's error after its kind.
	v, ok = thrown.Throw(*FailureReject(core.Failure{Kind: "QuotaError", Message: "too big"}), "emit")
	if !ok || v.ErrKind != "Error" || v.ErrMsg != "too big" || !v.Located {
		t.Fatalf("RejectFailure threw %+v", v)
	}
	err := &IsoJSError{Kind: ErrorRuntime, RuntimeKind: "ExecutionFailure", ReasonText: "Error: too big"}
	thrown.Name(err)
	if err.RuntimeKind != "QuotaError" {
		t.Fatalf("RuntimeKind = %q, want QuotaError", err.RuntimeKind)
	}
}

func TestThrownFunction(t *testing.T) {
	var thrown Thrown
	v := thrown.Function("__input", 1)
	if v.ErrKind != "TypeError" || !v.Located {
		t.Fatalf("Function returned %+v", v)
	}
	if v.ErrMsg != "Argument 1 to __input contains a function, which cannot be passed to the host." {
		t.Fatalf("Function message = %q", v.ErrMsg)
	}

	// Function records nothing for Name to use.
	err := &IsoJSError{Kind: ErrorRuntime, RuntimeKind: "ExecutionFailure", ReasonText: v.ErrMsg}
	thrown.Name(err)
	if err.RuntimeKind != "ExecutionFailure" {
		t.Fatalf("RuntimeKind = %q, want ExecutionFailure", err.RuntimeKind)
	}
}

func TestThrownNamedAndName(t *testing.T) {
	cases := []struct {
		name string
		err  *IsoJSError
		want string
	}{
		{"matching", &IsoJSError{Kind: ErrorRuntime, RuntimeKind: "ExecutionFailure", ReasonText: "Error: limit hit at 3:4"}, "LimitError"},
		{"other message", &IsoJSError{Kind: ErrorRuntime, RuntimeKind: "ExecutionFailure", ReasonText: "Error: something else"}, "ExecutionFailure"},
		{"other runtime kind", &IsoJSError{Kind: ErrorRuntime, RuntimeKind: "TypeError", ReasonText: "limit hit"}, "TypeError"},
		{"not a runtime error", &IsoJSError{Kind: ErrorTimeout, RuntimeKind: "ExecutionFailure", ReasonText: "limit hit"}, "ExecutionFailure"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var thrown Thrown
			thrown.Named("LimitError", "limit hit")
			thrown.Name(tc.err)
			if tc.err.RuntimeKind != tc.want {
				t.Fatalf("RuntimeKind = %q, want %q", tc.err.RuntimeKind, tc.want)
			}
		})
	}

	// Name uses the record up, so a second matching error keeps its kind.
	var thrown Thrown
	thrown.Named("LimitError", "limit hit")
	thrown.Name(&IsoJSError{Kind: ErrorRuntime, RuntimeKind: "ExecutionFailure", ReasonText: "unrelated"})
	again := &IsoJSError{Kind: ErrorRuntime, RuntimeKind: "ExecutionFailure", ReasonText: "limit hit"}
	thrown.Name(again)
	if again.RuntimeKind != "ExecutionFailure" {
		t.Fatalf("a used record renamed the error to %q", again.RuntimeKind)
	}

	// Name without a record, or with no error, changes nothing.
	thrown.Name(nil)
	plain := &IsoJSError{Kind: ErrorRuntime, RuntimeKind: "ExecutionFailure", ReasonText: "x"}
	thrown.Name(plain)
	if plain.RuntimeKind != "ExecutionFailure" {
		t.Fatalf("Name without a record renamed the error to %q", plain.RuntimeKind)
	}
}

func TestValueEncoderMethods(t *testing.T) {
	var gotFirst string
	var gotInput core.HostValue
	var gotCtx LiveContext
	posts := &testPosts{}
	step := &testEncodeStep{}
	enc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		maxDepth: u32Ptr(9),
		checkFn: func(first string) *core.Failure {
			gotFirst = first
			if strings.HasPrefix(first, "// bad") {
				return &core.Failure{Kind: "FormatError", Message: "bad header"}
			}
			return nil
		},
		stepFn: func(input core.HostValue) EncodeStep {
			gotInput = input
			return step
		},
		liveFn: func(ctx LiveContext) EncodePosts {
			gotCtx = ctx
			return posts
		},
	})

	if enc.EmitName() != "__emit" {
		t.Fatalf("EmitName() = %q", enc.EmitName())
	}
	if d := enc.MaxValueDepth(); d == nil || *d != 9 {
		t.Fatalf("MaxValueDepth() = %v", d)
	}
	if f := enc.Check("// ok"); f != nil || gotFirst != "// ok" {
		t.Fatalf("Check(ok) = %v, first = %q", f, gotFirst)
	}
	if f := enc.Check("// bad"); f == nil || f.Kind != "FormatError" {
		t.Fatalf("Check(bad) = %v", f)
	}
	if s := enc.Step(core.StringValue("in")); s != step || gotInput.Str != "in" {
		t.Fatalf("Step returned %v with input %+v", s, gotInput)
	}
	if p := enc.Live(LiveContext{}); p != posts || gotCtx.run != nil {
		t.Fatalf("Live returned %v", p)
	}
	if enc.String() != "ValueEncoder(__emit)" {
		t.Fatalf("String() = %q", enc.String())
	}
}

func TestBaseEncodePostsDefaults(t *testing.T) {
	var posts EncodePosts = &testPosts{}
	now := time.Now()
	if posts.Due(now) != nil || posts.Release() != nil || posts.Received(core.Null()) != nil {
		t.Fatal("expected no posts held back")
	}
	if _, ok := posts.NextDue(); ok {
		t.Fatal("expected no next due post")
	}
	if in := posts.Input(core.StringValue("x")); in.Str != "x" {
		t.Fatalf("Input changed the input: %+v", in)
	}
	if posts.Surfaces() != nil || posts.Recorded() != nil {
		t.Fatal("expected no surfaces and nothing recorded")
	}
	if saved := posts.Save(); saved.Value.Kind != core.KindNull {
		t.Fatalf("Save() = %+v, want null", saved)
	}
	posts.Delivered(core.Null())
	posts.Load(core.NullData())
	posts.Ended()

	// Post is the encoder's own.
	out, ret, rej := posts.Post(core.NumberValue(1), now)
	if rej != nil || len(out) != 1 || string(out[0]) != "1" || ret.Kind != core.KindUndefined {
		t.Fatalf("Post returned %q %+v %v", out, ret, rej)
	}
}
