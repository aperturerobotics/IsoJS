// Array destructuring from a generator that finishes before the pattern
// does: the pattern's later elements read undefined (vm.rs 4576-4577).
function* g0() {}
function* g1() { yield 1; }
function* g2() { yield 1; return 9; }
{ const [a, b] = g1(); console.log(a, b); }
{ const [a, b, c] = g2(); console.log(a, b, c); }
{ let a, b; [a, b] = g0(); console.log(a, b); }
{ const [, , x = 'd'] = g2(); console.log(x); }
