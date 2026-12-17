// Member writes that reach the circular value check, nullish bases, typed
// array elements, non-extensible arrays, length through a computed key and
// array prototype accessors.
function t(name, f) { try { console.log(name, JSON.stringify(f())); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
t("deep", () => { var a = {}; var b = { c: { d: { e: { f: a } } } }; a.z = b; return 1; });
t("wide", () => { var a = {}; var kids = []; for (var i = 0; i < 40; i++) kids.push({ n: i }); var b = {}; for (var i = 0; i < 40; i++) b["k" + i] = kids[i]; kids[39].back = a; a.b = b; return 1; });
t("wide2", () => { var a = {}; var b = {}; for (var i = 0; i < 40; i++) b["k" + i] = { x: { y: {} } }; b.k39.x.y.q = a; a.b = b; return 1; });
t("arrw", () => { var a = []; var b = [[], [], [[a]]]; a.push(b); return 1; });
t("mapw", () => { var a = {}; var m = new Map([[1, a]]); a.m = m; return 1; });
t("setw", () => { var a = {}; var s = new Set([a]); a.s = s; return 1; });
t("fnw", () => { var a = {}; var f = function () {}; f.a = a; a.f = f; return 1; });
t("errw", () => { var a = {}; var e = new Error("x"); e.a = a; a.e = e; return 1; });
t("ndef", () => { var u; var k = 1; u[k] = 2; });
t("nnul", () => { var u = null; var k = "a"; u[k] = 2; });
t("nund", () => { var u; u.x = 1; });
t("nnul2", () => { var u = null; u.x = 1; });
t("nundc", () => { var u; u.x += 1; });
t("nnulc", () => { var u = null; var k = "q"; u[k] += 1; });
t("taset", () => { var b = new Uint8Array(4); var i = 1; b[i] += 5; [b[2]] = [7]; for (b[3] of [9]); return Array.from(b); });
t("pe", () => { var a = [1, , 3]; Object.preventExtensions(a); var i = 1; a[i] = 2; return a; });
t("pe2", () => { var a = [1, , 3]; Object.preventExtensions(a); a["1"] = 2; return a; });
t("ps", () => { var a = [1, 2, 3]; a["3"] = 4; var k = "3"; return a; });
t("plen", () => { var a = [1, 2, 3]; var k = "length"; a[k] = 5; var r = a.length; a[k] = 1; return [r, a]; });
t("apset", () => { var got = []; Object.defineProperty(Array.prototype, "7", { set(v) { got.push(v); }, configurable: true }); var a = [1]; var i = 7; a[i] = 3; a["7"] = 4; delete Array.prototype[7]; return [got, a.length]; });
t("numset", () => { Object.defineProperty(Number.prototype, "zz", { set(v) { this; }, get() { return 1; }, configurable: true }); var k = "zz"; (5)[k] = 3; (5).zz = 4; return (5).zz; });
t("strset", () => { Object.defineProperty(String.prototype, "zz", { set(v) { }, get() { return 2; }, configurable: true }); var k = "zz"; "a"[k] = 3; return "a".zz; });
t("objset", () => { Object.defineProperty(Object.prototype, "yy", { set(v) { }, get() { return 2; }, configurable: true }); var k = "yy"; (5)[k] = 3; true.yy = 1; return [(5).yy, "s"[k]]; });
