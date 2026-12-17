// limits: heap=50000000
function t(name, f) { try { var r = f(); console.log(name, typeof r === "string" ? r : JSON.stringify(r)); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
var x = "x".repeat(50), k = "length";
t("h1", () => { var a = "length" + x; return a.length; });
t("h2", () => { var a = k + x + "!"; return a.length; });
t("h3", () => { var a = typeof x + x; return a.length; });
t("h4", () => { var a = `prototype${x}`; return a.length; });
t("h5", () => { var a = String(undefined) + x; return a.length; });
t("h6", () => { var s = "constructor"; s += x; s += x; return s.length; });
