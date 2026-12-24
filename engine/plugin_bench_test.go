package engine_test

import (
	"io"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// pluginCases are the kinds of work a bundled plugin does in a session with
// the ES6 extensions and the collector on. want is the result Node gives.
var pluginCases = []struct {
	name string
	want float64
	code string
}{
	{
		// Churn replaces short lived objects under a table of live ones.
		name: "Churn",
		want: 300000,
		code: `
const live = []; for (let i = 0; i < 40000; i++) live.push({ id: i, name: 'n' + i, tags: [i, i + 1], next: null })
let s = 0
for (let r = 0; r < 600000; r++) { const o = { a: r, b: { c: r } }; s += o.b.c & 1; live[r % 40000].next = o }
return s`,
	},
	{
		// Proto encodes and decodes messages as protobuf-es-lite does.
		name: "Proto",
		want: 205110000,
		code: `
class Writer { constructor(){ this.buf = []; this.chunks = [] }
 uint32(v){ while (v > 0x7f) { this.buf.push((v & 0x7f) | 0x80); v = v >>> 7 } this.buf.push(v); return this }
 tag(f,t){ return this.uint32(((f << 3) | t) >>> 0) }
 bytes(b){ this.uint32(b.byteLength); this.chunks.push(new Uint8Array(this.buf)); this.buf = []; this.chunks.push(b); return this }
 string(s){ return this.bytes(new TextEncoder().encode(s)) }
 finish(){ this.chunks.push(new Uint8Array(this.buf)); let n = 0; for (const c of this.chunks) n += c.length
  const out = new Uint8Array(n); let o = 0; for (const c of this.chunks) { out.set(c, o); o += c.length } return out } }
class Reader { constructor(b){ this.buf = b; this.pos = 0; this.len = b.length; this.view = new DataView(b.buffer, b.byteOffset, b.byteLength) }
 uint32(){ let r = 0, sh = 0; for (;;) { const b = this.buf[this.pos++]; r |= (b & 0x7f) << sh; if ((b & 0x80) === 0) return r >>> 0; sh += 7 } }
 bytes(){ const n = this.uint32(), s = this.pos; this.pos += n; return this.buf.subarray(s, s + n) }
 string(){ return new TextDecoder().decode(this.bytes()) } }
const enc = (m) => { const w = new Writer(); w.tag(1,0).uint32(m.id); w.tag(2,2).string(m.name); w.tag(3,2).bytes(m.body); return w.finish() }
const dec = (b) => { const r = new Reader(b), m = {}; while (r.pos < r.len) { const t = r.uint32(); switch (t >>> 3) { case 1: m.id = r.uint32(); break; case 2: m.name = r.string(); break; case 3: m.body = r.bytes(); break } } return m }
const body = new Uint8Array(256).fill(7); let n = 0
for (let i = 0; i < 20000; i++) { const m = dec(enc({ id: i, name: 'svc/Method' + (i & 63), body })); n += m.id + m.body.length }
return n`,
	},
	{
		// Rpc streams messages through async generators as starpc does.
		name: "Rpc",
		want: 168000,
		code: `
class Pushable { constructor(){ this.q = []; this.w = null; this.done = false }
 push(v){ if (this.w) { const w = this.w; this.w = null; w({ value: v, done: false }) } else this.q.push(v) }
 end(){ this.done = true; if (this.w) { this.w({ value: undefined, done: true }); this.w = null } }
 next(){ if (this.q.length) return Promise.resolve({ value: this.q.shift(), done: false }); if (this.done) return Promise.resolve({ value: undefined, done: true }); return new Promise((r) => { this.w = r }) }
 [Symbol.asyncIterator](){ return this } }
async function* map(src, f){ for await (const v of src) yield f(v) }
const calls = new Map(); let sum = 0
async function call(id){ const p = new Pushable(); calls.set(id, p); const out = (async () => { for await (const m of map(p, (x) => ({ ...x, seen: true }))) sum += m.n })()
 for (let i = 0; i < 8; i++) { p.push({ id, n: i, method: 'x' }); await null } p.end(); await out; calls.delete(id) }
for (let i = 0; i < 1500; i++) await Promise.all([call(i * 4), call(i * 4 + 1), call(i * 4 + 2), call(i * 4 + 3)])
return sum`,
	},
	{
		// ProxyReflect reads and calls through a forwarding get trap.
		name: "ProxyReflect",
		want: 20000300000,
		code: `
const target = { a: 1, b: 2, f(x) { return x + this.a } }
const p = new Proxy(target, { get(t, k, r) { return Reflect.get(t, k, r) } }); let s = 0
for (let i = 0; i < 200000; i++) { s += p.a + p.f(i) }
return s`,
	},
	{
		// GlobalWrites counts in a property of globalThis.
		name: "GlobalWrites",
		want: 45000150000,
		code: `
let s = 0; globalThis.counter = 0
for (let i = 0; i < 300000; i++) { globalThis.counter = globalThis.counter + 1; s += Math.max(counter, i) }
return s`,
	},
	{
		// Events adds and removes one listener per event, so its Set only
		// ever holds one live entry.
		name: "Events",
		want: 800040000,
		code: `
class Emitter { _h = new Map(); on(k, f) { let l = this._h.get(k); if (!l) this._h.set(k, l = new Set()); l.add(f); return () => l.delete(f) } emit(k, ...a) { const l = this._h.get(k); if (l) for (const f of [...l]) f(...a) } }
const e = new Emitter(); let s = 0; const wm = new WeakMap()
for (let i = 0; i < 40000; i++) { const st = { n: i }; const off = e.on('d', (x, y) => { s += x + wm.get(st).v }); wm.set(st, { v: i & 3 }); e.emit('d', i, 2); off() }
return s`,
	},
	{
		// TryJson round trips small records and catches errors.
		name: "TryJson",
		want: 109629,
		code: `
let s = 0
for (let i = 0; i < 20000; i++) { try { if (i % 3 === 0) throw new TypeError('bad ' + i); const o = JSON.parse(JSON.stringify({ i, l: [1, 2, 3], n: { a: 'x' } })); const { l: [x, ...rest], n: { a = 'q' } } = o; s += x + rest.length + a.length } catch (err) { s += err instanceof TypeError ? err.message.length : 0 } }
return s`,
	},
}

// pluginSession is a session as a plugin host configures one.
func pluginSession() *engine.Session {
	heap := uint64(64 << 20)
	return engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout: io.Discard, DefineGlobalThis: true, AllowDynamicFunction: true,
		Limits: vm.Limits{MaxHeapBytes: &heap, Collect: true, AllowCircular: true, AllowFunctionConstructors: true},
	})
}

// TestPluginCases checks each case's result.
func TestPluginCases(t *testing.T) {
	for _, c := range pluginCases {
		t.Run(c.name, func(t *testing.T) {
			val, err := pluginSession().Eval(c.code)
			if err != nil {
				t.Fatal(err)
			}
			if val.Num != c.want {
				t.Fatalf("got %v, want %v", val.Num, c.want)
			}
		})
	}
}

// BenchmarkPlugin times each case on a fresh session.
func BenchmarkPlugin(b *testing.B) {
	for _, c := range pluginCases {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := pluginSession().Eval(c.code); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
