const m = new Map([[NaN, 1], [0, 2], [-0, 3], ["0", 4], [1n, 5]])
console.log(m.get(NaN), m.get(0), m.size, m.get(1n))
