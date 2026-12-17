// limits: array=1000 heap=4000000
function t(name, f) { try { console.log(name, JSON.stringify(f())); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
t("unsp", () => { var a = [1]; a[5000] = 2; a[500] = 3; a.length = 600; return [a.length, a[500], a[0], a[599]]; });
t("unsp2", () => { var a = [1, 2]; a[5000] = 2; a[700] = 4; a[1] = 9; a.length = 800; return [a.length, a[700], a[1]]; });
t("unsp3", () => { var a = [1, 2, 3]; a[5000] = 2; a.length = 2; return [a.length, a[0], a[2]]; });
t("unsp4", () => { var a = []; a[5000] = 2; a.length = 0; a.push(1); return a; });
t("unsp5", () => { var a = [1]; a[9000] = 1; a[10] = 5; var k = "length"; a[k] = 20; return [a.length, a[10]]; });
t("emptysh", () => { var o = { a: 1 }; delete o.a; return [Object.keys(o), Object.entries(o), JSON.stringify(o), Object.assign({}, o)]; });
t("emptysh2", () => { class C { constructor() { } } var c = new C(); return [Object.keys(c), Object.entries(c), { ...c }]; });
t("emptysh3", () => { var o = {}; o.x = 1; delete o.x; for (var k in o) return k; return Object.getOwnPropertyNames(o); });
