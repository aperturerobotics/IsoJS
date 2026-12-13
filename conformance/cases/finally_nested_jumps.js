// Jumps out of finally blocks see only the controls outside their try.
let log = []
function a() {
  try {
    try { return 'inner' } finally { log.push('f1'); for (let i = 0; i < 3; i++) { if (i === 1) break; log.push('i' + i) } }
  } finally { log.push('f2') }
}
function b() {
  outer: for (let i = 0; i < 3; i++) {
    try { continue outer } finally { log.push('c' + i); if (i === 1) break outer }
  }
  return 'b'
}
function c() {
  let n = 0
  while (n < 5) { n++; try { return [1, 2, n] } finally { if (n < 3) continue } }
  return 'none'
}
function d() { try { throw new Error('x') } catch (e) { return 'caught' } finally { log.push('fd') } }
function e() { for (const v of [1, 2, 3]) { try { if (v === 2) return v } finally { log.push('v' + v) } } }
return [a(), b(), c(), d(), e(), 1 + (() => { try { return 2 } finally { log.push('x') } })(), log]
