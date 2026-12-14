// Diagnostics psychoscript gives for unsupported or invalid uses that no
// other case reaches.
const out = [];
const t = (i, f) => { try { out.push([i, f()]); } catch (e) { out.push([i, e.name, e.message]); } };
t("yield* no throw", () => {
  const inner = { [Symbol.iterator]() { return { next() { return { done: false, value: 1 }; } }; } };
  const g = (function* () { yield* inner; })();
  g.next();
  return g.throw(new Error("x"));
});
t("reduce empty", () => [].values().reduce((a, b) => a + b));
t("defineProperty arr accessor", () => Object.defineProperty([1], 0, { get() { return 1; } }));
t("defineProperty arr attrs", () => Object.defineProperty([1], 0, { value: 2, enumerable: false }));
t("descriptor both", () => Object.defineProperty({}, "a", { get() {}, value: 1 }));
t("length readonly", () => Object.defineProperty([1], "length", { writable: false }));
t("new Headers bad", () => new Headers(5));
t("new Promise bad", () => new Promise(5));
t("new Promise native", () => typeof new Promise(Math.max));
t("new Boolean", () => new Boolean(1));
t("new Number", () => new Number(1));
t("new String", () => new String("a"));
t("localeCompare null", () => "a".localeCompare("b", null));
t("caller", () => { function f() {} return f.caller; });
t("arguments prop", () => { function f() {} return f.arguments; });
t("Symbol()", () => Symbol("d"));
t("super no proto", () => {
  const o = { m() { return super.x; } };
  Object.setPrototypeOf(o, null);
  return o.m();
});
t("fn toString recv", () => Function.prototype.toString.call({}));
t("iter return non-object", () => {
  const it = { [Symbol.iterator]() { return { next() { return { done: false }; }, return() { return 1; } }; } };
  for (const x of it) break;
});
t("json circular", () => { const a = []; a.push(a); return JSON.stringify(a); });
t("json circular obj", () => { const a = {}; a.a = a; return JSON.stringify(a); });
t("typed index", () => { const u = new Uint8Array(2); Object.defineProperty(u, 5, { value: 1 }); });
t("reflect non-object", () => Reflect.ownKeys(1));
t("getPrototypeOf", () => Object.defineProperty(1, "a", {}));
t("Array.fromAsync", () => typeof Array.fromAsync);
console.log(JSON.stringify(out));
(async () => {
  const r = [];
  const a = async (i, f) => { try { r.push([i, await f()]); } catch (e) { r.push([i, e.name, e.message]); } };
  await a("race empty", () => Promise.race([]));
  await a("body twice", async () => { const res = new Response("x"); await res.text(); return res.text(); });
  await a("stream locked", async () => { const res = new Response("x"); res.body.getReader(); return res.body.getReader(); });
  console.log(JSON.stringify(r));
})();
