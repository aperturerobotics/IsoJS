// Reads through primitives and promises: string indexes past the end, the
// prototypes of number, string, bigint and symbol values, destructuring a
// promise, array elements inherited from array prototypes, and the text of
// built-in iterators.
function t(name, f) { try { console.log(name, JSON.stringify(f())); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
var y = Symbol.iterator; var kp = "__proto__"; var kk = "description";
t("big", () => String(BigInt(3) + 1n));
t("bigproto", () => (1n).__proto__ === BigInt.prototype);
t("symproto", () => y.__proto__ === Symbol.prototype);
t("numproto", () => (5).__proto__ === Number.prototype);
t("symdesc", () => y[kk]);
t("bigkp", () => (2n)[kp] === BigInt.prototype);
t("symkp", () => y[kp] === Symbol.prototype);
t("strkp", () => "s"[kp] === String.prototype);
t("strk5", () => { var k = "5"; return ["abc"[k], "abc"[String(1)]]; });
t("create", () => { var o = Object.create([1, 2, 3]); return [o[1], o["2"], o[5]]; });
t("create2", () => { var o3 = Object.create(Object.create([4, , 6])); return [o3[0], o3[1], o3[2]]; });
t("dthen", () => { const { then } = Promise.resolve(1); return typeof then; });
t("dproto", () => { const { __proto__: pp } = Promise.resolve(1); return pp === Promise.prototype; });
t("dctor", () => { const { constructor: c } = Promise.resolve(1); return c === Promise; });
t("setdesc", () => { y.description = 3; return y.description; });
t("setlen", () => { "abc".length = 3; return 1; });
t("setbp", () => { (1n).__proto__ = null; return 1; });
t("setnk", () => { (5)[kp] = {}; return 1; });
t("setsd", () => { var o = Object.create(Symbol.prototype); o.description = 1; return o.description; });
t("setsk", () => { var o = Object.create(Symbol.prototype); o[kk] = 1; return o.description; });
t("setcaller", () => { var o = Object.create(function () {}); o.caller = 1; return o.caller; });
t("ie", () => { var a = Array.from({ length: 800 }, (_, i) => i * 2); var o = Object.create(a); return [o[700 + 77], o[799 + 1]]; });
t("ap", () => { Array.prototype[833] = "P"; var a = []; a.length = 900; var i = 833; var r = [a[i], a.at(-67)]; delete Array.prototype[833]; return r; });
t("mai", () => String("a".matchAll(/a/g)));
t("vals", () => String([].values()) + String(new Map().keys()) + String("x"[Symbol.iterator]()));
