const t = (f) => { try { return f() } catch (e) { return [e.name, e.message] } }
// Closures that capture names bound by a parameter's pattern, default or
// rest, including a default whose closure captures a later parameter.
const out = []
out.push(t(() => (([a]) => (() => a)())([1])))
out.push(t(() => (({ a, b: [c] }) => () => a + c)({ a: 2, b: [3] })()))
out.push(t(() => ((a = 3) => () => a)()()))
out.push(t(() => (function ([a], ...[b]) { return () => a + b })([4], 5)()))
out.push(t(() => ((a = () => b, b = 6) => a())()))
out.push(t(() => ((a = b, b = 1) => a)()))
out.push(t(() => ((...r) => () => r)(7, 8)()))
out.push(t(() => ((a = 1, b = () => a) => { a = 9; return b() })()))
out.push(t(() => (({ a } = { a: 10 }, [b] = [a + 1]) => [() => a, () => b].map((g) => g()))()))
out.push(t(() => ((b = a, a) => b)(undefined, 2)), t(() => ((a = a) => a)()), t(() => ((a = 1, b) => () => [a, b])(undefined, 2)()))
out.push(t(() => (function (a = 1, b) { var a; var b; return [a, b, arguments.length] })(undefined, 3)))
return out
