// Iterator.from reads a string's Symbol.iterator through String.prototype
// and calls what it finds, with the string as this.
const own = String.prototype[Symbol.iterator];
function show(label, f) {
  try { console.log(label, f()); } catch (e) { console.log(label, e.constructor.name, e.message); }
}
show("builtin", () => Iterator.from("a\u{1F600}b").toArray().length);
Object.defineProperty(String.prototype, Symbol.iterator, {
  configurable: true,
  get() { console.log("getter", typeof this, this.length); return own; },
});
show("getter", () => [...Iterator.from("ab")].join());
Object.defineProperty(String.prototype, Symbol.iterator, {
  configurable: true, writable: true,
  value: function () { return [this.length, "x"][Symbol.iterator](); },
});
show("data", () => Iterator.from("abc").toArray().join());
String.prototype[Symbol.iterator] = undefined;
show("nullish", () => Iterator.from("abc"));
String.prototype[Symbol.iterator] = 5;
show("number", () => Iterator.from("abc"));
Object.defineProperty(String.prototype, Symbol.iterator, {
  configurable: true,
  get() { throw new RangeError("no"); },
});
show("throws", () => Iterator.from("abc"));
Object.defineProperty(String.prototype, Symbol.iterator, { configurable: true, writable: true, value: own });
show("restored", () => [..."hi"].join() + Iterator.from("hi").toArray().join());
