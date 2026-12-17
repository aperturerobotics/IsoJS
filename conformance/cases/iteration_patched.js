function t(name, f) { try { console.log(name, JSON.stringify(f())); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
t("argsPatched", () => {
  var orig = Array.prototype[Symbol.iterator];
  Array.prototype[Symbol.iterator] = function* () { yield "p"; };
  try { function f() { return [...arguments]; } var a = f(1, 2); var b = [...[5, 6]]; return [a, b]; } finally { Array.prototype[Symbol.iterator] = orig; }
});
t("argsGetter", () => { function f() { Object.defineProperty(arguments, Symbol.iterator, { get() { return function* () { yield "g"; }; } }); return [...arguments]; } return f(1); });
t("arrIterNextGet", () => {
  var it = [1, 2, 3][Symbol.iterator]();
  var n = it.next;
  Object.defineProperty(it, "next", { get() { return n; } });
  return [...{ [Symbol.iterator]() { return it; } }];
});
t("arrIterNextOwn", () => {
  var it = [1, 2, 3][Symbol.iterator]();
  var n = it.next; var c = 0;
  it.next = function () { c++; return n.call(this); };
  var r = [...{ [Symbol.iterator]() { return it; } }]; return [r, c];
});
t("protoNext", () => {
  var AIP = Object.getPrototypeOf([][Symbol.iterator]());
  var n = AIP.next; var c = 0;
  AIP.next = function () { c++; return n.call(this); };
  try { var r = [...[1, 2]]; var r2 = []; for (var x of [3, 4]) r2.push(x); var [a, b] = [5, 6]; return [r, r2, a, b, c]; } finally { AIP.next = n; }
});
t("protoNextGet", () => {
  var AIP = Object.getPrototypeOf([][Symbol.iterator]());
  var n = AIP.next; var c = 0;
  Object.defineProperty(AIP, "next", { get() { c++; return n; }, configurable: true });
  try { var r = [...[1, 2]]; var r2 = []; for (var x of [3, 4]) r2.push(x); return [r, r2, c]; } finally { Object.defineProperty(AIP, "next", { value: n, writable: true, configurable: true }); }
});
t("mapNext", () => {
  var MIP = Object.getPrototypeOf(new Map()[Symbol.iterator]());
  var n = MIP.next; var c = 0;
  MIP.next = function () { c++; return n.call(this); };
  try { return [[...new Map([[1, 2]])], [...new Set([3])], c]; } finally { MIP.next = n; }
});
t("strNext", () => {
  var SIP = Object.getPrototypeOf(""[Symbol.iterator]());
  var n = SIP.next; var c = 0;
  SIP.next = function () { c++; var r = n.call(this); return r; };
  try { return [[..."ab"], c]; } finally { SIP.next = n; }
});
t("genNextGet", () => {
  function* g() { yield 1; yield 2; }
  var it = g();
  var n = it.next;
  Object.defineProperty(it, "next", { get() { return n; } });
  return [...{ [Symbol.iterator]() { return it; } }];
});
t("resultGetDone", () => {
  var it = { i: 0, next() { var self = this; self.i++; return { get done() { return self.i > 2; }, get value() { return self.i; } }; } };
  var s = { [Symbol.iterator]() { return it; } };
  var r = []; for (var x of s) r.push(x); it.i = 0; var [a, b, c] = s; it.i = 0; var sp = [...s]; return [r, a, b, c, sp];
});
t("resultThrowDone", () => {
  var it = { next() { return { get done() { throw new Error("d"); } }; } };
  return [...{ [Symbol.iterator]() { return it; } }];
});
t("resultThrowVal", () => {
  var it = { next() { return { done: false, get value() { throw new Error("v"); } }; } };
  var r = []; for (var x of { [Symbol.iterator]() { return it; } }) r.push(x); return r;
});
t("helper", () => { var it = [1, 2, 3].values().map(x => x * 2); return [...it]; });
t("helperDstr", () => { var it = [1, 2, 3].values().filter(x => x > 1); var [a, b] = it; return [a, b]; });
t("helperNextGet", () => { var it = [1, 2].values().map(x => x); var n = it.next; Object.defineProperty(it, "next", { get() { return n; } }); return [...{ [Symbol.iterator]() { return it; } }]; });
t("iterFrom", () => { var it = Iterator.from({ next() { return this.i++ < 2 ? { value: this.i, done: false } : { done: true }; }, i: 0 }); return [...it]; });
t("iterFromGet", () => { var o = { i: 0 }; Object.defineProperty(o, "next", { get() { return function () { return o.i++ < 2 ? { value: o.i, done: false } : { done: true }; }; } }); var it = Iterator.from(o); return [...it, ...Iterator.from({ next() { return { done: true }; } })]; });
