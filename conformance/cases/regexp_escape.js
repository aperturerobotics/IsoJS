// known-broken: RegExp.escape missing and lastIndex is an own property
const out = [];
const inputs = ["a.b*c", "1x", "Zz", " -_,", "^$\\.*+?()[]{}|/", "\t\n\v\f\r", "=<>#&!%:;@~'\x60\"", "  ﻿", "\ud800x", "é", ""];
for (const s of inputs) out.push(RegExp.escape(s));
for (const v of [1, null, undefined, {}]) { try { RegExp.escape(v) } catch (e) { out.push(e.name + ": " + e.message) } }
out.push([RegExp.escape.length, RegExp.escape.name, new RegExp(RegExp.escape("a.b")).test("a.b"), new RegExp(RegExp.escape("a.b")).test("axb")]);
const d = Object.getOwnPropertyDescriptor(RegExp.prototype, "lastIndex");
out.push([typeof d.get, typeof d.set, d.enumerable, d.configurable]);
try { out.push(RegExp.prototype.lastIndex) } catch (e) { out.push(e.name + ": " + e.message) }
const r = /a/g; r.lastIndex = 3;
out.push([Object.getOwnPropertyNames(r), r.lastIndex, "lastIndex" in r, Object.hasOwn(r, "lastIndex")]);
return out;
