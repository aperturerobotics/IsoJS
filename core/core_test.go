package core

import "testing"

func TestHostValueFieldCallAndJSON(t *testing.T) {
	// Later duplicate keys win for lookups and JSON output.
	obj := ObjectValue(
		HostField{Key: "a", Value: NumberValue(1)},
		ObjectField{Key: "a", Value: StringValue("x")},
	)
	if v, ok := obj.Field("a"); !ok || v.Str != "x" {
		t.Fatalf("Field(a) = %+v, %v", v, ok)
	}
	if got := (Data{Value: obj}).ToJSONString(); got != `{"a":"x"}` {
		t.Fatalf("ToJSONString = %s", got)
	}

	// Both function forms are callable through HostValue.Call.
	sync := FuncValue(NewSyncHostFunction(func(args []HostValue) (HostValue, error) { return args[0], nil }))
	plain := FunctionValue(func(args []HostValue, _ *CallContext) (HostValue, error) { return args[0], nil })
	for _, fn := range []HostValue{sync, plain} {
		if v, err := fn.Call([]HostValue{BoolValue(true)}, &CallContext{}); err != nil || !v.Bool {
			t.Fatalf("Call = %+v, %v", v, err)
		}
	}
}

func TestRuntimeBuilderSourceLimitAndExecute(t *testing.T) {
	limit := 4
	if _, diag := NewRuntime().WithLimits(Limits{MaxSourceBytes: &limit}).Compile("12345"); diag == nil || diag.Kind != DiagnosticResourceLimit {
		t.Fatalf("expected resource limit diagnostic, got %+v", diag)
	}

	rt := NewRuntime().WithGlobals(func(*Run) []NamedGlobal {
		return []NamedGlobal{{Name: "input", Value: FunctionValue(func([]HostValue, *CallContext) (HostValue, error) {
			return StringValue("hi"), nil
		})}}
	})
	compiled, diag := rt.Compile("return input();")
	if diag != nil {
		t.Fatalf("Compile: %v", diag)
	}
	if out := rt.Execute(compiled); out.Diagnostic != nil || out.Data.Value.Str != "hi" {
		t.Fatalf("Execute = %+v", out)
	}
}
