class V { constructor(x, y) { this.x = x; this.y = y; this.z = 0 } dot(o) { return this.x * o.x + this.y * o.y } bump() { this.z++ } }
const vs = []
for (let i = 0; i < 1000; i++) vs.push(new V(i, i + 1))
let s = 0
for (let r = 0; r < 100; r++) for (let i = 1; i < 1000; i++) { const a = vs[i], b = vs[i - 1]; s += a.dot(b) % 7; a.bump() }
return [s, vs[5].z]
