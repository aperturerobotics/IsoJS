// toFixed, toExponential and toPrecision pick the larger value on an exact
// tie, and toString(radix) prints the shortest digits that round trip.
console.log((2.5).toFixed(0), (0.5).toFixed(0), (-2.5).toFixed(0), (1.25).toFixed(1), (2.5).toFixed())
console.log((2.5).toExponential(0), (12.5).toExponential(1), (0.125).toExponential(1))
console.log((2.5).toPrecision(1), (0.125).toPrecision(2), (125).toPrecision(2), (-2.5).toPrecision(1))
console.log((0.1).toString(3), (0.5).toString(3), (0.1).toString(2), Math.PI.toString(7))
console.log((1e-7).toString(36), (0.000001).toString(5), Number.MIN_VALUE.toString(2).length)
