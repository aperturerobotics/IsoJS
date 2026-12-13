const out = [];
const inputs = ["a.b*c", "1x", "Zz", " -_,", "^$\\.*+?()[]{}|/", "\t\n\v\f\r", "=<>#&!%:;@~'\x60\"", "  ﻿", "\ud800x", "é", ""];
for (const s of inputs) out.push(RegExp.escape(s));
for (const v of [1, null, undefined, {}]) { try { RegExp.escape(v) } catch (e) { out.push(e.name + ": " + e.message) } }
out.push([RegExp.escape.length, RegExp.escape.name, new RegExp(RegExp.escape("a.b")).test("a.b"), new RegExp(RegExp.escape("a.b")).test("axb")]);
try { out.push(RegExp.prototype.lastIndex) } catch (e) { out.push(e.name + ": " + e.message) }
const d = Object.getOwnPropertyDescriptor(RegExp.prototype, "lastIndex");
out.push([typeof d.get, typeof d.set, d.enumerable, d.configurable, d.get.name, d.get.length]);
try { d.get.call({}) } catch (e) { out.push(e.name + ": " + e.message) }
for (const x of ["5", { valueOf() { return 7 } }, -2.5]) { const re = /a/g; re.lastIndex = x; out.push(re.lastIndex) }
try { const o = Object.create(RegExp.prototype); o.lastIndex = 2 } catch (e) { out.push(e.name + ": " + e.message) }
const g = /a/g; g.exec("aa"); out.push([g.lastIndex, structuredClone(g).lastIndex, delete g.lastIndex, g.lastIndex]);
const r = /a/g; r.lastIndex = 3;
out.push([Object.getOwnPropertyNames(r), r.lastIndex, "lastIndex" in r, Object.hasOwn(r, "lastIndex")]);
return out;
