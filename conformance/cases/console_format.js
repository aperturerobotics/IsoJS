function main() {
class K { constructor() { this.x = 1; } }
class D extends K {}
const o = { a: 1, "b c": "s\n\"q", get g() { return 1; }, set s(v) {}, get gs() { return 1; }, set gs(v) {} };
try { console.log(1, "str", null, undefined, true, 1n, -0, NaN, 1e21, Symbol.iterator); } catch (e) { console.log("!", 0, e.name, e.message); }
try { console.log([1, 2, [3]], [, 1], [undefined, null], { a: 1 }, {}, []); } catch (e) { console.log("!", 1, e.name, e.message); }
try { console.log(o); } catch (e) { console.log("!", 2, e.name, e.message); }
try { console.log(new K(), new D(), K, D, class {}, function f() {}, () => 1, Math.max); } catch (e) { console.log("!", 3, e.name, e.message); }
try { console.log(new Map([[1, { a: 2 }]]), new Set([1, "a"]), new WeakMap(), new WeakSet()); } catch (e) { console.log("!", 4, e.name, e.message); }
try { console.log(new Date(0), /a\/b/gi, new Error("e"), new TypeError("t")); } catch (e) { console.log("!", 5, e.name, e.message); }
try { console.log(new Uint8Array([1, 2]), new Float64Array([1.5]), new ArrayBuffer(3), new DataView(new ArrayBuffer(4), 1), new BigInt64Array([2n])); } catch (e) { console.log("!", 6, e.name, e.message); }
try { console.log(Promise.resolve(1), [1, 2].values(), new Map().keys(), (function* () {})()); } catch (e) { console.log("!", 7, e.name, e.message); }
try { console.log(new URL("http://a/b?c"), new URLSearchParams("a=1&b=2"), new Headers({ a: "1" })); } catch (e) { console.log("!", 8, e.name, e.message); }
try { console.log((function () { return arguments; })(1, 2), Object.create(null), new Number(3), new String("ab"), new Boolean(true)); } catch (e) { console.log("!", 9, e.name, e.message); }
try { let deep = {}; let p = deep; for (let i = 0; i < 40; i++) { p.n = {}; p = p.n; } console.log(deep); } catch (e) { console.log("!", 11, e.name, e.message); }
try { console.info("info"); console.debug("dbg"); console.warn("warn", 1); console.error("err", { a: 1 }); } catch (e) { console.log("!", 12, e.name, e.message); }
try { console.dir({ a: [1] }, { depth: 0 }); console.dir(); } catch (e) { console.log("!", 13, e.name, e.message); }
try { console.assert(true, "no"); console.assert(false); console.assert(false, "msg", 1); console.assert(0, { a: 1 }); } catch (e) { console.log("!", 14, e.name, e.message); }
try { console.count(); console.count(); console.count("x"); console.countReset(); console.count(); console.countReset("nope"); } catch (e) { console.log("!", 15, e.name, e.message); }
try { console.group("g1"); console.log("in\nline"); console.groupCollapsed(); console.log("deeper"); console.groupEnd(); console.groupEnd(); console.groupEnd(); console.log("out"); } catch (e) { console.log("!", 16, e.name, e.message); }
try { console.trace(); console.trace("t", 1); } catch (e) { console.log("!", 17, e.name, e.message); }
try { console.time(); console.time(); console.timeEnd("nope"); console.timeLog("nope"); } catch (e) { console.log("!", 18, e.name, e.message); }
try { console.table([{ a: 1, b: "x" }, { a: 2, c: true }]); console.table({ r: { a: 1 }, s: 2 }); console.table([1, [2, 3]], ["0"]); console.table(5); console.table(); console.table(() => 1); } catch (e) { console.log("!", 19, e.name, e.message); }
try { console.log(typeof console.table, Object.keys(console).sort().join()); } catch (e) { console.log("!", 20, e.name, e.message); }
try { console.log("%s is %d", "a", 1, "%o"); } catch (e) { console.log("!", 21, e.name, e.message); }
}
main();
return 1;
