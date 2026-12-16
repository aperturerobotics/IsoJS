function main() {
  const out = [];
  const t = (f) => { try { return f(); } catch (e) { return e.constructor.name + ':' + e.message; } };
  const d = new Date(0), r = /a+b/gi, e = new RangeError('bad'), u8 = new Uint8Array([1, 2]), f32 = new Float32Array([1.5]);
  const keys = [d, r, e, u8, f32, new ArrayBuffer(2), new DataView(new ArrayBuffer(2)), [d, [r]], new Map(), new Set(), new URL('http://x.test/a?b=1'), new URLSearchParams('a=1&b=2'), Promise.resolve(1), function f() {}, new Error('')];
  for (const k of keys) {
    out.push(t(() => { undefined[k] = 1; }), t(() => null[k]), t(() => { const n = null; n[k] += 1; }), t(() => { delete null[k]; }));
    out.push(t(() => [...String.prototype[Symbol.iterator].call(k)].length));
    out.push(t(() => String(new RegExp(k))));
  }
  return out;
}
main()
