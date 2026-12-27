package hostfunc

import "testing"

const benchJSONPayload = "{\"id\":12345,\"name\":\"aperture-robotics\",\"active\":true,\"tags\":[\"alpha\",\"beta\",\"gamma\",\"delta\"],\"meta\":{\"count\":42,\"score\":987654,\"region\":\"us-west-2\",\"note\":\"hello world from isojs\"}}"

func BenchmarkParseJSONObject(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		res := ParseJSON(benchJSONPayload)
		if res.IsErr() {
			b.Fatalf("ParseJSON failed: %v", res.Thrown)
		}
	}
}

func TestParseJSONEdgeCases(t *testing.T) {
	in := "{\"a\":1,\"b\":-0,\"c\":-42,\"d\":\"hi\\n\\u0041\\uD83D\\uDE80\",\"e\":\"\\uD800\",\"f\":6,\"g\":7,\"h\":8,\"i\":9,\"a\":99}"
	res := ParseJSON(in)
	if res.IsErr() {
		t.Fatalf("ParseJSON failed: %v", res.Thrown)
	}
	if res.Value.Kind != HostObject || len(res.Value.ObjectVal) != 9 {
		t.Fatalf("unexpected object: %+v", res.Value)
	}
	if res.Value.ObjectVal[0].Value.NumVal != 99 {
		t.Fatalf("duplicate key a not overwritten: %v", res.Value.ObjectVal[0].Value)
	}
	if res.Value.ObjectVal[2].Value.NumVal != -42 {
		t.Fatalf("negative int mismatch: %v", res.Value.ObjectVal[2].Value)
	}
	if got := res.Value.ObjectVal[3].Value.StrVal.ToStringLossy(); got != "hi\nA\U0001F680" {
		t.Fatalf("escaped string mismatch: %q", got)
	}
	if res.Value.ObjectVal[4].Value.StrVal.IsWellFormed() {
		t.Fatalf("lone surrogate should remain ill-formed")
	}
}
