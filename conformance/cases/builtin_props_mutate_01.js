// Programs that add, change and delete properties of built-in objects and
// prototypes, and class fields that redefine existing properties.
const log = (...a) => console.log(...a)
Math.extra = 1; log(Math.extra, Object.keys(Math).length)
delete Math.extra; log("extra" in Math)
delete JSON.parse; log(typeof JSON.parse)
Array.prototype.myLast = function () { return this[this.length - 1] }; log([1, 2, 3].myLast())
delete Array.prototype.myLast
String.prototype.shout = function () { return this.toUpperCase() + "!" }; log("hi".shout())
Number.prototype.twice = function () { return this * 2 }; log((4).twice())
delete Number.prototype.toFixed; log(typeof (1).toFixed)
Object.freeze(Math); log(Object.isFrozen(Math))
Object.prototype.inherited = 7; log({}.inherited); delete Object.prototype.inherited
class A { constructor() { Object.defineProperty(this, "x", { value: 1, writable: false, configurable: true, enumerable: false }) } }
class B extends A { x = 2 }
const b = new B(); log(b.x, Object.getOwnPropertyDescriptor(b, "x").writable, Object.keys(b))
class C extends A { constructor() { super(); this.y = 1 } y = 0; z = 3 }
log(JSON.stringify(new C()))
const o = { a: 1 }; Object.defineProperty(o, "a", { enumerable: false }); class D { constructor() { return o } }
class E extends D { a = 5 }
new E(); log(o.a, Object.keys(o))
const many = {}; for (let i = 0; i < 40; i++) many["k" + i] = i
for (let i = 0; i < 40; i += 3) delete many["k" + i]
many.k0 = "back"; log(Object.keys(many).length, many.k0, many.k39)
const f = function () {}; f.prop = 1; delete f.name; delete f.length; log(f.name, f.length, Object.keys(f))
console.log("missing", delete Math.nope, delete JSON.nope, "nope" in Math);
