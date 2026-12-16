function f() { let a = [0, 0, 0], i = 0; a[i + 1] = 'x'; a[i + 2] = null; return a.join() } console.log(f())

