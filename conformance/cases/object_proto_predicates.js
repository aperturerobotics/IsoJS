const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Object.prototype.isPrototypeOf, propertyIsEnumerable and the null,
// undefined and arguments tags.
const p = {}; const o = Object.create(p); Object.defineProperty(o, 'h', { value: 1, enumerable: false }); o.v = 2
console.log(p.isPrototypeOf(o), Object.prototype.isPrototypeOf(o), o.isPrototypeOf(p), Object.prototype.isPrototypeOf.call(p, 1))
console.log(o.propertyIsEnumerable('h'), o.propertyIsEnumerable('v'), o.propertyIsEnumerable('toString'), [1].propertyIsEnumerable(0), [1].propertyIsEnumerable('length'))
console.log(Object.prototype.toString.call(null), Object.prototype.toString.call(undefined), Object.prototype.toString.call((function () { return arguments })()))
console.log(t(() => Object.prototype.propertyIsEnumerable.call(null, 'x')), t(() => Object.prototype.isPrototypeOf.call(null, {})), t(() => Object.prototype.isPrototypeOf.call(null, 1)))
