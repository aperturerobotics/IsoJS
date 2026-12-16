function f() { let n = 3, s = [], o = { i: 0 }; let i = 0; for (; i < n; o.i++) { s.push(i); i++ } return s.join() + o.i } console.log(f())

