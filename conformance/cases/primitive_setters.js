// Writes on primitives whose prototype chain has a program accessor: the
// setter runs with the primitive as this for plain, computed, compound,
// logical, destructuring and for-of targets; a getter without a setter, or
// no accessor, fails before an update reads the member.
function t(name, f) { try { console.log(name, JSON.stringify(f())); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
var log = [];
Object.defineProperty(Number.prototype, "zz", { set(v) { log.push(["set", typeof this, this + 0, v]); }, get() { log.push(["get", typeof this]); return 10; }, configurable: true });
Object.defineProperty(String.prototype, "go", { get() { return "G" + this; }, configurable: true });
Object.defineProperty(Object.prototype, "ww", { set(v) { log.push(["oset", typeof this, v]); }, configurable: true });
t("plain", () => { (5).zz = 3; var k = "zz"; (6)[k] = 4; return log.splice(0); });
t("compound", () => { var n = 7; n.zz += 1; return log.splice(0); });
t("ccomp", () => { var n = 7; var k = "zz"; n[k] *= 2; return log.splice(0); });
t("incr", () => { var n = 8; n.zz++; ++n.zz; return log.splice(0); });
t("logical", () => { var n = 9; n.zz ||= 2; n.zz &&= 3; n.zz ??= 4; return log.splice(0); });
t("destr", () => { var n = 1; [n.zz] = [5]; ({ a: n.zz } = { a: 6 }); return log.splice(0); });
t("forof", () => { var n = 2; for (n.zz of [1, 2]); return log.splice(0); });
t("getonly", () => { "ab".go = 1; });
t("getonlyk", () => { var k = "go"; "ab"[k] = 1; });
t("getonlyc", () => { var s = "ab"; s.go += "x"; });
t("strlen", () => { "ab".length = 1; });
t("stridx", () => { var k = 0; "ab"[k] = "z"; });
t("oset", () => { true.ww = 1; (3n).ww = 2; Symbol.iterator.ww = 3; var k = "ww"; "s"[k] = 4; return log.splice(0); });
t("ret", () => { var r = ((5).zz = 42); return [r, log.splice(0)]; });
t("strict", () => { "use strict"; (5).zz = 1; return log.splice(0); });
t("throwset", () => { Object.defineProperty(Number.prototype, "tt", { set(v) { throw new RangeError("no " + v); }, configurable: true }); (1).tt = 5; });
t("getgo", () => [(1).zz, "q".go, log.splice(0)]);
Object.defineProperty(Number.prototype, "lg", { get() { log.push("lg-get"); return 1; }, configurable: true });
t("getonlylog", () => { var n = 3; try { n.lg += 1; } catch (e) { log.push(e.message); } return log.splice(0); });
t("getonlylogk", () => { var n = 3; var k = { toString() { log.push("key"); return "lg"; } }; try { n[k] += 1; } catch (e) { log.push(e.message); } return log.splice(0); });
t("keyorder", () => { var n = 3; var k = { toString() { log.push("key"); return "zz"; } }; n[k] += 1; return log.splice(0); });
Number.prototype.dd = 1;
t("dataproto", () => { try { (5).dd = 2; } catch (e) { log.push(e.message); } try { var n = 5; n.dd += 2; } catch (e) { log.push(e.message); } return [(5).dd, log.splice(0)]; });
t("missingc", () => { var n = 5; n.nope += 1; });
t("missingk", () => { var n = 5; var k = "nope"; n[k] ??= 1; });
t("symthis", () => { Symbol.iterator.ww = 7; var k = Symbol.iterator; return log.splice(0); });
t("setret", () => { Object.defineProperty(String.prototype, "rr", { set(v) { return 99; }, configurable: true }); var s = "a"; var r = (s.rr = 5); var k = "rr"; var r2 = (s[k] = 6); return [r, r2]; });
