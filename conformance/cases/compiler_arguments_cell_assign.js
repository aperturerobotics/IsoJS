function f(a) { const g = () => arguments; arguments = 3; return g() }
f(1)
