// Rounding increments of each base, with fraction digits that allow them.
for (const inc of [1, 2, 5, 10, 20, 25, 50, 100, 200, 250, 500, 1000, 2000, 2500, 5000]) {
  const o = { roundingIncrement: inc, maximumFractionDigits: 3, minimumFractionDigits: 3 }
  try { console.log(inc, (1.23456).toLocaleString("en-US", o), (-7.77777).toLocaleString("en-US", { ...o, roundingMode: "halfEven" })) } catch (e) { console.log(inc, e.name, e.message) }
}
console.log((5).toLocaleString("en-US", { roundingIncrement: 25, maximumFractionDigits: 2, minimumFractionDigits: 2 }))
