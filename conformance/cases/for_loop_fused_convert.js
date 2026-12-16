// A counting loop whose test compares two locals compiles to one fused step;
// an object or BigInt counter, an object limit, and a function counter each
// take its converting path, and objects that yield strings compare as text.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const f = () => 1
  t(() => { const r = []; let n = 3; for (let i = { valueOf() { return 0 } }; i < n; i++) r.push(i); return r })
  t(() => { const r = []; let n = 2n; for (let i = { valueOf() { return 0n } }; i <= n; i++) r.push(String(i)); return r })
  t(() => { const r = []; let n = { valueOf() { r.push('v'); return 3 } }; for (let i = { valueOf() { return 1 } }; i < n; i++) r.push(i); return r })
  t(() => { const r = []; let n = { valueOf() { return 2 } }; for (let i = 0; i <= n; i++) r.push(i); return r })
  t(() => { const r = []; let n = 4; for (let i = f; i < n; i++) r.push(i); return r })
  t(() => { const r = []; let n = f; for (let i = 0; i < n; i++) r.push(i); return r })
  t(() => { const r = []; let n = 3; for (let i = '1'; i < n; i++) r.push(i); return r })
  t(() => { const r = []; let n = 3n; for (let i = 1n; i < n; i++) r.push(String(i)); return r })
  t(() => { const r = []; let n = { valueOf() { throw new RangeError('lim') } }; for (let i = { valueOf() { return 0 } }; i < n; i++) r.push(i); return r })
  t(() => { const r = []; let n = 3; for (let i = { valueOf() { throw new RangeError('idx') } }; i < n; i++) r.push(i); return r })
  t(() => { const r = []; let a = { valueOf() { return 'b' } }; let b = { valueOf() { return 'ab' } }; if (a < b) r.push('lt'); if (b <= a) r.push('le'); while (b < a) { r.push('w'); b = 'c' } return r })
  return out
}
main()
