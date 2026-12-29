package engine_test

import (
	"io"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
)

func TestRound4FastPathEdgeCases(t *testing.T) {
	// Verify Promise.resolve, Array.join, Array.shift, bytes, and combinator fast paths.
	cases := []struct {
		name string
		code string
		want float64
	}{
		{
			name: "PromiseResolveThenable",
			code: `
				const thenable = { then(resolve) { resolve(42) } }
				return await Promise.resolve(thenable)
			`,
			want: 42,
		},
		{
			name: "PromiseResolveObjectProtoThen",
			code: `
				Object.prototype.then = function(resolve) { resolve(this.v + 1) }
				try {
					return await Promise.resolve({ v: 9 })
				} finally {
					delete Object.prototype.then
				}
			`,
			want: 10,
		},
		{
			name: "ArrayJoinPlainStringsAndNullish",
			code: `
				const arr = []
				for (let i = 0; i < 3000; i++) arr.push(i % 5 === 0 ? null : i % 7 === 0 ? undefined : "x" + i)
				const joined = arr.join(",")
				const parts = joined.split(",")
				return parts.length === 3000 && parts[0] === "" && parts[1] === "x1" && parts[7] === "" ? 1 : 0
			`,
			want: 1,
		},
		{
			name: "ArrayShiftSingleQueueReuse",
			code: `
				const q = []
				let sum = 0
				for (let i = 0; i < 500; i++) {
					q.push(i)
					sum += q.shift()
				}
				return q.length === 0 ? sum : -1
			`,
			want: 124750,
		},
		{
			name: "BytesFastPathsAndFallbacks",
			code: `
				const enc = new TextEncoder()
				const dec = new TextDecoder()
				const a = enc.encode("hello")
				const b = enc.encode("world")
				const out = new Uint8Array(10)
				out.set(a, 0)
				out.set(b, 5)
				const sub = out.subarray(2, 8)
				const neg = out.subarray(-5)
				const utf8 = dec.decode(enc.encode("hi-\u2603"))
				return dec.decode(sub) === "llowor" && dec.decode(neg) === "world" && utf8 === "hi-\u2603" ? 1 : 0
			`,
			want: 1,
		},
		{
			name: "PromiseCombinatorsSlabState",
			code: `
				const a = await Promise.all([Promise.resolve(1), Promise.resolve(2)])
				const s = await Promise.allSettled([Promise.resolve(3), Promise.reject("e")])
				const r = await Promise.race([Promise.resolve(4), Promise.resolve(5)])
				const y = await Promise.any([Promise.reject("a"), Promise.resolve(6)])
				return a[0] + a[1] + s[0].value + (s[1].status === "rejected" ? 1 : 0) + r + y
			`,
			want: 17,
		},
	}

	// Run each edge case in a fresh session and check the numeric result.
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess := engine.NewSession(io.Discard)
			val, err := sess.Eval(tc.code)
			if err != nil {
				t.Fatalf("%s failed: %v", tc.name, err)
			}
			if val.Num != tc.want {
				t.Fatalf("%s = %v, want %v", tc.name, val.Num, tc.want)
			}
		})
	}
}
