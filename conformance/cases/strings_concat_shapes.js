function t(name, f) { try { console.log(name, JSON.stringify(f())); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
var M = "\u{10FFFF}";
t("mark1", () => { var s = "a" + M; var i = 7; return [(s + i).length, (i + s).length, (s + 1.5).length, (2.25 + s).length]; });
t("mark2", () => { var s = M + "bc"; return [s + s, (s + s).length, [s, s, s].join("").length]; });
t("numfirst", () => { var s = "abcdefghijklmnop"; var r = []; for (var x of [1.5, 1e21, -0.125, 123456789012, NaN]) { r.push(x + s, s + x); } return r; });
t("numfirst2", () => { var s = "ab"; var r = []; for (var x of [0.1, 1e-7, 3.14159]) { r.push(x + s, s + x); } return r; });
t("long", () => { var s = "x".repeat(50); var i = 3; return [(i + s).length, (s + i).length, (1.75 + s).length]; });
t("tmpl", () => { var a = "é", b = 12; return [`${b}${a}`, `${a}${b}`, b + a, a + b]; });
t("mark3", () => { var s = "é" + M; return [s + 3, 3 + s, s + "z", "z" + s, (s + s + s).length]; });
t("emptyc", () => { var a = ""; return [a + a, a.concat(), "".concat(a, a), [].join()]; });
t("grow", () => { var s = ""; for (var i = 0; i < 40; i++) s += "ab" + i; var t2 = s; s += "end"; t2 += "x"; return [s.length, t2.length]; });
t("grow2", () => { var a = "q".repeat(30); var b = a + "y".repeat(40); var c = a + "z"; b += c; c += b; return [b.length, c.length]; });
t("grow3", () => { var a = "k".repeat(25) + M; var b = a; a += a; b += "w"; a += b; return [a.length, b.length]; });
