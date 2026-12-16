// An element assignment whose array and key are plain locals and whose value
// is a call: the key is read before the call, then converted, and a key of
// another kind, an offset added to a non-number index, or a receiver that is
// not an array takes the slow path.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const v = (x) => x
  t(() => { const a = {}; const k = 'p'; a[k] = v(1); return a })
  t(() => { const a = []; const k = '2'; a[k] = v(1); return a })
  t(() => { const a = {}; const log = []; const k = { toString() { log.push('k'); return 'q' } }; a[k] = (log.push('v'), 3); return [a, log] })
  t(() => { const a = {}; const log = []; const k = { toString() { log.push('k'); return 'q' } }; a[k] = v(log.push('v')); return [a, log] })
  t(() => { const a = {}; const k = 's'; a[k + 1] = v(2); return a })
  t(() => { const a = {}; const k = { valueOf() { return 4 } }; a[k + 1] = v(2); return a })
  t(() => { const a = {}; const k = { valueOf() { throw new TypeError('vo') } }; a[k + 1] = v(2); return a })
  t(() => { const a = {}; const k = Symbol.iterator; a[k] = v(5); return typeof a[Symbol.iterator] })
  t(() => { const a = new Map(); const k = 1; a[k] = v(6); return [a.size, a[1]] })
  t(() => { const a = 'str'; const k = 0; a[k] = v(7); return a })
  t(() => { const a = null; const k = 0; a[k] = v(8); return a })
  t(() => { const a = undefined; const k = { toString() { return 'z' } }; a[k] = v(8); return a })
  t(() => { const a = function () {}; const k = 2; a[k + 1] = v(9); return a[3] })
  t(() => { const a = {}; const k = null; a[k] = v(1); a[k + 1] = v(2); return a })
  t(() => { const a = {}; const k = true; a[k] = v(1); a[k + 1] = v(2); return a })
  t(() => { const a = {}; const k = 10n; a[k] = v(1); a[k + 1] = v(2); return a })
  t(() => { const a = Object.freeze({}); const k = 'x'; a[k] = v(1); return a })
  t(() => { 'use strict'; const a = Object.freeze([1]); const k = 0; a[k] = v(1); return a })
  t(() => { const a = new Uint8Array(2); const k = '1'; a[k] = v(300); a[k + 1] = v(5); return [...a] })
  t(() => { const a = [1, 2]; const k = 0; a[k] = v({ o: 1 }); a[k + 1] = v([2]); return a })
  return out
}
main()
