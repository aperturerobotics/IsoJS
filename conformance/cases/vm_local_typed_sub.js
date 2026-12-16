const buf = new ArrayBuffer(16)
const f = new Float32Array(buf, 4, 2)
const u = new Uint8Array(buf, 8, 4)
f[0] = 2.5
u[1] = 9
function rd(a, i) { const v = a[i]; return v }
console.log(rd(f, 0), rd(f, 1), rd(u, 1), rd(u, 4))
