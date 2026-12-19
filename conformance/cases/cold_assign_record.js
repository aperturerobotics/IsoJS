// Object.assign copies a plain record's enumerable data properties in key
// order, stopping at the first property the target refuses.
const src = { a: 1, b: 2, c: 3 };
Object.defineProperty(src, "hidden", { value: 9, enumerable: false });
const out = Object.assign({ z: 0 }, src, { d: 4 });
console.log(JSON.stringify(out), Object.keys(out).join(","));

// A target property that is read only stops the copy after the keys before it.
const ro = {};
Object.defineProperty(ro, "b", { value: "keep", writable: false, enumerable: true });
try {
  Object.assign(ro, src);
} catch (e) {
  console.log(e instanceof TypeError, ro.a, ro.b, "c" in ro);
}

// A frozen target takes nothing.
const frozen = Object.freeze({ a: 0 });
try {
  Object.assign(frozen, src);
} catch (e) {
  console.log(e instanceof TypeError, JSON.stringify(frozen));
}

// Index keys come first and symbols last, as the slow path orders them.
const sym = Symbol.toStringTag;
const mixed = { b: 1, 2: "two", a: 2, 1: "one", [sym]: "sym" };
const m = Object.assign({}, mixed);
console.log(Object.keys(m).join(","), m[sym]);

// Assigning a record to itself or into an existing key keeps the order.
const self = { x: 1, y: 2 };
Object.assign(self, self, { x: 3 });
console.log(JSON.stringify(self));

// Copied object values are the same objects.
const inner = { n: 1 };
const holder = Object.assign({}, { inner });
console.log(holder.inner === inner);

// A setter on the target's prototype runs for its key in order.
const seen = [];
const proto = { set b(v) { seen.push("b=" + v); } };
const withSetter = Object.assign(Object.create(proto), src);
console.log(seen.join(","), Object.keys(withSetter).join(","));
