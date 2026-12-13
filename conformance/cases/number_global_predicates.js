const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// The global isFinite and isNaN coerce; the Number versions do not.
console.log(isFinite('12'), isFinite('x'), isFinite(null), Number.isFinite('12'), isNaN('x'), Number.isNaN('x'), isFinite(Infinity), isFinite(true))
console.log(t(() => isFinite(1n)), t(() => isFinite(Symbol())), isFinite({ valueOf() { return 3 } }))
