function* g() { function f() { var yield = 1; return yield; } yield f(); }
console.log(g().next().value);
