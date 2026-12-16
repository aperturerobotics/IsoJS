const h = -(2n ** 1048511n)
const x = h * 2n
console.log(x < 0n, (x / h) === 2n)
try { h * 4n } catch (e) { console.log(e.name, e.message) }
try { x - 1n } catch (e) { console.log(e.name, e.message) }
