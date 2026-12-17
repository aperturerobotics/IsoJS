function t(name, f) { try { console.log(name, JSON.stringify(f())); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
function mk(n, opts) {
  var i = 0;
  var it = {};
  var nextFn = function () {
    i++;
    var r = {};
    if (opts.resGet) {
      Object.defineProperty(r, "done", { get() { return i > n; } });
      Object.defineProperty(r, "value", { get() { return i * 10; } });
    } else { r.done = i > n; r.value = i * 10; }
    return r;
  };
  if (opts.nextGet) Object.defineProperty(it, "next", { get() { return nextFn; } });
  else it.next = nextFn;
  if (opts.ret) it.return = function () { return {}; };
  var src = {};
  if (opts.iterGet) Object.defineProperty(src, Symbol.iterator, { get() { return function () { return it; }; } });
  else src[Symbol.iterator] = function () { return it; };
  return src;
}
var combos = [{}, { nextGet: 1 }, { resGet: 1 }, { iterGet: 1 }, { nextGet: 1, resGet: 1, iterGet: 1 }, { ret: 1, nextGet: 1 }];
combos.forEach(function (o, k) {
  t("spread" + k, () => [...mk(3, o)]);
  t("forof" + k, () => { var r = []; for (var x of mk(3, o)) { r.push(x); if (o.ret && x == 20) break; } return r; });
  t("dstr" + k, () => { var [a, , ...b] = mk(4, o); return [a, b]; });
  t("from" + k, () => Array.from(mk(2, o)));
  t("call" + k, () => Math.max(...mk(3, o)));
  t("set" + k, () => [...new Set(mk(2, o))]);
  t("yield" + k, () => { function* g() { yield* mk(2, o); } return [...g()]; });
});
t("args", () => { function f() { return [...arguments]; } return f(1, 2, 3); });
t("args2", () => { function f() { var r = []; for (var x of arguments) r.push(x); var [a, b] = arguments; return [r, a, b]; } return f(4, 5); });
t("badget", () => { var s = {}; Object.defineProperty(s, Symbol.iterator, { get() { return 1; } }); return [...s]; });
t("badget2", () => { var s = {}; Object.defineProperty(s, Symbol.iterator, { get() { return 1; } }); for (var x of s); });
t("badget3", () => { var s = {}; Object.defineProperty(s, Symbol.iterator, { get() { return 1; } }); var [a] = s; });
t("throwget", () => { var s = {}; Object.defineProperty(s, Symbol.iterator, { get() { throw new Error("g"); } }); return [...s]; });
t("throwget2", () => { var s = {}; Object.defineProperty(s, Symbol.iterator, { get() { throw new Error("g2"); } }); for (var x of s); });
t("nextthrow", () => { var s = mk(2, {}); var it = s[Symbol.iterator](); Object.defineProperty(it, "next", { get() { throw new Error("n"); } }); return [...s]; });
t("undefget", () => { var s = {}; Object.defineProperty(s, Symbol.iterator, { get() { return undefined; } }); return [...s]; });
t("arrget", () => { var a = [1, 2]; Object.defineProperty(a, Symbol.iterator, { get() { return function* () { yield 9; }; } }); return [...a]; });
t("strobj", () => { var s = new String("ab"); Object.defineProperty(s, Symbol.iterator, { get() { return function* () { yield 7; }; } }); return [...s]; });
