// One call site reads a prototype method across changes to the receiver and
// the prototype; every read must see the current property.
const proto = { greet() { return 'proto' }, x: 1 };
const o = Object.create(proto);
const read = (r) => r.greet;
const val = (r) => r.x;
const out = [];
for (let i = 0; i < 3; i++) out.push(read(o)());
o.greet = () => 'own';
out.push(read(o)());
delete o.greet;
out.push(read(o)());
proto.greet = () => 'replaced';
out.push(read(o)());
Object.defineProperty(proto, 'greet', { get() { return () => 'getter' }, configurable: true });
out.push(read(o)());
delete proto.greet;
out.push(String(read(o)));
proto.greet = () => 'readded';
out.push(read(o)());
out.push(read(Object.create({ greet() { return 'other' } }))());
out.push(read(o)());
out.push(val(Object.create(proto)));
proto.x = 2;
out.push(val(Object.create(proto)));
delete proto.pad;
proto.pad = 0;
delete proto.x;
out.push(String(val(Object.create(proto))));
console.log(out.join(' '));

// Arrays and maps share call sites with plain objects.
const len = (r) => r.length;
const first = (r) => r[0];
const m = new Map();
const setOf = (r) => r.set;
console.log(len([1, 2]), len({ length: 7 }), len([]), first([5]), first({ 0: 'z' }));
console.log(typeof setOf(m), typeof setOf(new Set()), typeof setOf({}), String(setOf(Object.create(Map.prototype)) === Map.prototype.set));
const arr = [];
const push = (r) => r.push;
console.log(push(arr) === Array.prototype.push);
arr.push = () => 'own push';
console.log(push(arr)());
const fn = function named() {};
const nameOf = (r) => r.name;
console.log(nameOf({}), nameOf(Object.create({ name: 'p' })), nameOf(fn), nameOf(Object.create({ name: 'q' })));
