// A TDZ-checked local read while it holds a string being built (vm.rs 5712).
switch (1) { case 1: let s = 'a'; for (let i = 0; i < 5; i++) s += 'b' + i; console.log(s); console.log(s.length); }
{ function g() { return t; } let t = 'x'; for (let i = 0; i < 4; i++) t += i; console.log(t, g()); }
function h() { try { return u; } finally {} let u = ''; }
try { h(); } catch (e) { console.log(e.constructor.name); }
for (let k = 0; k < 2; k++) { let w = 'p'; w += k; w += 'q'; const z = w; console.log(z, w); }
