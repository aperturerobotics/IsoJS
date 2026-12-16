function* g() { try { for (const x of [1, 2]) { try { if (x > 1) break; yield x } finally { yield 9 } } } finally { yield 8 } }
console.log([...g()].join())
L: for (const a of [1, 2]) { for (const b of [3]) { try { continue L } finally { console.log(a, b) } } }
