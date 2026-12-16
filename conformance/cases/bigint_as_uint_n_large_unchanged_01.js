const n = 2n ** 150n
console.log(BigInt.asUintN(200, n) === n, BigInt.asIntN(200, n) === n, BigInt.asIntN(151, n) < 0n, BigInt.asUintN(151, n) === n)
console.log(BigInt.asUintN(200, -n) > 0n, BigInt.asIntN(64, 2n ** 70n + 5n))
