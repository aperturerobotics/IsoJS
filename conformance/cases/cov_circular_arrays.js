const a = [[1]]
const box = [a]
const wide = []
for (let i = 0; i < 12; i++) wide.push([i, [i]])
a.push(wide)
try { wide[3][1].push(box) } catch (e) { console.log(e.message) }
try { wide[11][1][0] = a } catch (e) { console.log(e.message) }
console.log(a.length, wide.length)
