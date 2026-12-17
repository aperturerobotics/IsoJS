function t(name, f) { try { console.log(name, String(f())); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
var k5 = 5, kd = "description";
t("stridx", () => "abc"[k5]);
t("stridx2", () => { var i = 2.0; return "abc"[i + 3]; });
t("symdesc", () => Symbol.iterator[kd]);
t("symdesc2", () => { var s = Symbol.iterator; var { description } = s; return description; });
t("protodesc", () => { var { description } = Symbol.prototype; return description; });
t("protosize", () => { var { size } = Map.prototype; return size; });
t("big1", () => { Object.defineProperty(BigInt.prototype, "zz", { get() { return typeof this; }, set(v) { this.q = v; }, configurable: true }); return (5n).zz; });
t("big2", () => { var b = 5n; b.zz = 3; return b.zz; });
t("big3", () => { var b = 5n; b["zz"] = 3; return b["zz"]; });
t("num1", () => { Object.defineProperty(Number.prototype, "zz", { get() { return typeof this; }, configurable: true }); var n = 5; return n.zz + n["zz"]; });
t("num2", () => { "use strict"; var n = 5; n.zz = 1; return 1; });
t("inh", () => { var p = [0, 1, 2]; var a = Object.create(p); var i = 1e3; return [a[1], a[i], a[i - 999]]; });
t("inh2", () => { var a = Object.create([7, 8]); var k = "1"; return a[k] + a[+k]; });
