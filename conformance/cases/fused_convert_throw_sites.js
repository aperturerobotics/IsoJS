// A conversion that throws inside a fused a + b * c, a * b + c, a - b * c,
// a * b - c or a * b + c * d, at each stage of the fused instruction.
function main() {
  const out = []
  const bad = { valueOf() { throw new RangeError('v') } }
  const big = { valueOf() { return 1n } }
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  t(() => { let a = 1, b = bad, c = 2; return a + b * c })
  t(() => { let a = bad, b = 2, c = 3; return a + b * c })
  t(() => { let a = big, b = 2, c = 3; return a + b * c })
  t(() => { let a = 1, b = big, c = 2; return a + b * c })
  t(() => { let a = bad, b = 2, c = 3; return a * b + c })
  t(() => { let a = 2, b = 3, c = big; return a * b + c })
  t(() => { let a = 1, b = bad, c = 2; return a - b * c })
  t(() => { let a = big, b = 2, c = 3; return a - b * c })
  t(() => { let a = 2, b = 3, c = big; return a * b - c })
  t(() => { let a = 2, b = bad, c = 3, d = 4; return a * b + c * d })
  t(() => { let a = 2, b = 3, c = bad, d = 4; return a * b + c * d })
  t(() => { let a = 2, b = 3, c = big, d = 4; return a * b + c * d })
  t(() => { let a = big, b = 3, c = 2, d = 4; return a * b + c * d })
  return out
}
main()
