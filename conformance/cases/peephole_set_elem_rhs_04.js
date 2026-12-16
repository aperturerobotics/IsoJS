var g = 9
function f() { let a = [0, 0, 0], i = 0, h = 4; a[i + 1] = g; a[i] = h; (() => h)(); return a.join() }
console.log(f())
