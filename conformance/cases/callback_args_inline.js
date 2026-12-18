// Array.from mapping: index, this, fewer and more parameters, arrows.
console.log(Array.from({ length: 4 }, (_, k) => k * 2).join());
console.log(Array.from([5, 6], function (x, i) { return this.base + x + i; }, { base: 100 }).join());
console.log(Array.from("abc", (c) => c.toUpperCase()).join());
console.log(Array.from([1, 2], function (a, b, c, d) { return [a, b, c, d, arguments.length].join("/"); }).join(" "));
console.log(Array.from(new Set([3, 4]), (x, i, ...rest) => x + i + rest.length).join());
const obj = { m() { return Array.from([1, 2], () => this.tag); }, tag: "T" };
console.log(obj.m().join());

// Native, bound and nested mapping functions.
console.log(Array.from(["1", "2"], Number).map((x) => x + 1).join());
console.log(Array.from([1, 2], Math.max.bind(null, 10)).join());
const twice = (x) => x * 2;
console.log(Array.from([1, 2], (x) => Array.from([x, x + 1], twice).join("+")).join(" "));
function fromSelf(n) { return n === 0 ? [0] : Array.from([n], (x) => fromSelf(x - 1).length + x); }
console.log(fromSelf(5).join());

// A throwing mapper, then the same mapper reused.
let calls = 0;
const boom = (x) => { calls++; if (x === 2) throw new Error("at " + x); return x; };
try { Array.from([1, 2, 3], boom); } catch (e) { console.log(e.message, calls); }
console.log(Array.from([1, 3], boom).join(), calls);

// Typed arrays: from with a mapper, and the callback methods.
const ta = Uint8Array.from([1, 2, 3], (x, i) => x * 10 + i);
console.log(ta.join());
console.log(ta.map((x, i, a) => x + i + a.length).join());
console.log(ta.filter((x) => x > 15).join());
console.log(ta.find((x, i) => i === 1), ta.findLast((x) => x < 30), ta.findIndex((x) => x === 32));
let seen = [];
ta.forEach(function (x, i, a) { seen.push(this.p + x + i + (a === ta)); }, { p: "p" });
console.log(seen.join());
console.log(ta.some((x) => x > 30), ta.every((x) => x > 5));
console.log(ta.reduce((a, x, i, arr) => a + x + i + arr.length, 0), ta.reduceRight((a, x) => a + "," + x));
console.log(new Float64Array([1.5, 2.5]).reduce((a, x) => a * x));
try { ta.reduce((a, x) => { if (x === 21) throw new RangeError("r"); return a + x; }); } catch (e) { console.log(e.name, e.message); }
console.log(ta.map(Math.sqrt).join());

// groupBy on Object and Map with index and generators.
function* gen() { yield 1; yield 2; yield 3; yield 4; }
console.log(JSON.stringify(Object.groupBy(gen(), (x, i) => (x + i) % 3)));
const mg = Map.groupBy([1, 2, 3, 4, 5], (x) => (x % 2 ? "odd" : "even"));
console.log([...mg].map(([k, v]) => k + ":" + v.join()).join(" "));
try { Object.groupBy([1, 2], () => { throw new TypeError("g"); }); } catch (e) { console.log(e.name, e.message); }
console.log(JSON.stringify(Object.groupBy([1, 2, 3], String)));

// Many calls in a loop.
let total = 0;
for (let r = 0; r < 300; r++) total += Array.from({ length: 50 }, (_, k) => k).reduce((a, b) => a + b, 0);
console.log(total);
