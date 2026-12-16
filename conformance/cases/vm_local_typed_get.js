function rd(a, i) { const v = a[i]; const w = a[i + 1]; return [v, w] }
const u = new Uint8Array([1, 2, 3])
const c = new Uint8ClampedArray([300, 4])
const f = new Float32Array([1.5, 0.1])
console.log(rd(u, 0), rd(u, 2), rd(u, 5), rd(c, 0), rd(f, 0), rd(f, 1), rd(f, 9), rd([1, 2], 0), rd("ab", 0), rd({ 0: 1 }, 0))
