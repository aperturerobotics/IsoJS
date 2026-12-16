const a = [0, 0, 0, 0, 0, 0]
let x = 2, y = 0
for (let i = 0; i < 1; i++) { a[0] = undefined; a[1] = -x; a[2] = x + 1; a[3] = x && y; a[4] = x ? 1 : 2; a[5] = !x }
console.log(a)
