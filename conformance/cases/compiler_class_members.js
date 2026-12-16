class A { get x() { return 1 } set x(v) {} *g() { yield 1 } ["c" + 1]() { return 2 } p = 3; static s = 4; static { } }
const a = new A()
console.log(a.x, [...a.g()], a.c1(), a.p, A.s)
