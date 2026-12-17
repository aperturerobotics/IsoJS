function t(name, f) { try { console.log(name, JSON.stringify(f())); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
async function ta(name, f) { try { console.log(name, JSON.stringify(await f())); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
var log = [];
(async function () {
  await ta("awaitUndefGet", async () => { var s = {}; Object.defineProperty(s, Symbol.asyncIterator, { get() { return undefined; } }); for await (var x of s); });
  await ta("awaitSyncUndefGet", async () => { var s = {}; Object.defineProperty(s, Symbol.iterator, { get() { return undefined; } }); for await (var x of s); });
  await ta("awaitNullGet", async () => { var s = {}; Object.defineProperty(s, Symbol.asyncIterator, { get() { return null; } }); Object.defineProperty(s, Symbol.iterator, { get() { return null; } }); for await (var x of s); });
  await ta("yieldStarUndefGet", async () => { var s = {}; Object.defineProperty(s, Symbol.asyncIterator, { get() { return undefined; } }); async function* g() { yield* s; } for await (var x of g()); });
  t("syncNullGet", () => { var s = {}; Object.defineProperty(s, Symbol.iterator, { get() { return null; } }); var [a] = s; });
  t("genStarUndefGet", () => { var s = {}; Object.defineProperty(s, Symbol.iterator, { get() { return undefined; } }); function* g() { yield* s; } return [...g()]; });
  t("arrFromUndefGet", () => { var s = { length: 1, 0: 5 }; Object.defineProperty(s, Symbol.iterator, { get() { return undefined; } }); return Array.from(s); });
  t("argsBefore", () => { function f() { Object.defineProperty(arguments, Symbol.iterator, { get() { return function* () { yield "g"; }; } }); return [...arguments]; } return f(1); });
  t("restoreNoIter", () => {
    var AIP = Object.getPrototypeOf([][Symbol.iterator]());
    var n = AIP.next; AIP.next = function () { return n.call(this); }; AIP.next = n;
    function f() { Object.defineProperty(arguments, Symbol.iterator, { get() { return function* () { yield "h"; }; } }); return [...arguments]; }
    return f(1);
  });
  t("argsAfter", () => { function f() { Object.defineProperty(arguments, Symbol.iterator, { get() { return function* () { yield "g"; }; } }); return [...arguments]; } return f(1); });
})();
