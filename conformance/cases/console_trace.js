const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// console.trace prints a Trace line with its arguments.
console.trace('here', 1)
console.trace()
