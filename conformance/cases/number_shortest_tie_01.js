// Ties in shortest digits: between 2^50 and 2^51 a double steps by a
// quarter, so x.25 and x.75 sit exactly halfway between two 17 digit
// decimals, and JavaScript prints the even one.
const base = 2 ** 50
for (let i = 0; i < 24; i++) {
  const x = base + i + 0.25, y = base + i + 0.75
  console.log(String(x), String(y), String(-y), (y / 1e5).toString(), y.toPrecision(17))
}
// toFixed past 15 digits reads the exact expansion, carrying a 9 when the
// next digit rounds up; whole number toFixed past 2^52 takes it too.
for (const v of [0.83746908209646, 0.031011751469749993, 0.11268477562336998]) console.log(v.toFixed(16), v.toFixed(17), v.toFixed(20))
for (const v of [1e20, 2 ** 53, 4503599627370497, 123456789012345680000]) console.log(v.toFixed(0), v.toFixed(1))
console.log((0.5).toFixed(30), (1e-300).toFixed(100), (-1e-300).toFixed(2), (-0).toFixed(2))
