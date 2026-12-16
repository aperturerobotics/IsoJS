function f(a) { const g = () => arguments.length; return [arguments[0], g()] }
f(7, 8)
