const out = [];
function t(name, fn) { try { out.push(name + ": " + JSON.stringify(fn())); } catch (e) { out.push(name + ": " + e.name + ": " + e.message); } }
out.push(new URLSearchParams("a=1"), new Headers({a: "1"}), new URL("http://a/"));
const s = new URLSearchParams("a=1"); s.x = 2;
out.push({s, d: [new URL("http://q/"), new Headers([["s", "1"], ["s", "2"]])]});
const u = new URL("http://z/"); u.toJSON = () => 6; out.push(u);
const h = new Headers({b: "1"}); h.toJSON = () => 7; out.push(h);
out.push(new URLSearchParams("a=\uD800"), new URLSearchParams("a=1").keys());
return out;
