function f() { let s = 2, d = 0, out = []; d = s + 1.5; out.push(d); d = s - 4294967296; out.push(d); d = s * -0; out.push(Object.is(d, -0)); return out.join() } console.log(f())

