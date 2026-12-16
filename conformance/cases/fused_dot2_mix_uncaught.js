// An uncaught BigInt mix in the sum of a fused a * b + c * d.
function f() { let a = 2, b = 3, c = { valueOf() { return 1n } }, d = 4n
  return a * b + c * d }
f()
