// Joins short and long, ASCII and not, and nested; splits; key order
// for ordinary objects, arrays and functions; entries past the stack list.
const show = (label, x) => console.log(label, JSON.stringify(x));

// Joins that fit the 64 byte stack buffer, end at its edge, or pass it.
show("short", [1, 2, 3].join("-"));
show("edge64", ["a".repeat(30), "b".repeat(33)].join("|"));
show("edge65", ["a".repeat(31), "b".repeat(33)].join("|"));
show("long", Array.from({ length: 40 }, (_, i) => "item" + i).join(","));
show("nums", [0, -0, NaN, Infinity, -Infinity, 1e21, 1.5e-7, 123456789.125, -42].join(" "));
show("holes", [1, , 3, null, undefined, "x"].join("/"));
show("nonascii", ["é", "日本", "🙂"].join("·"));
show("empty", [].join(","));
show("onechar", ["z"].join(","));
show("nested", [1, [2, [3, [4]]], "x"].join(";"));
show("pair", ["\ud83d", "\ude42"].join(""));
show("pairlen", ["\ud83d", "\ude42"].join("").length);
show("paireq", ["\ud83d", "\ude42"].join("") === "\u{1F642}");
show("pairmap", new Map([["\u{1F642}", 1]]).get(["\ud83d", "\ude42"].join("")));
show("lone", ["a\ud83d", "b"].join("").charCodeAt(1));
show("objsep", [1, 2].join({ toString() { return "+"; } }));
show("objel", [1, { toString() { return "o"; } }, 3].join());
const big = Array.from({ length: 3000 }, (_, i) => i).join("");
show("biglen", big.length);
show("bigtail", big.slice(-12));
const reused = [];
for (let i = 0; i < 50; i++) reused.push([i, i + 1].join(":"));
show("reused", reused.slice(45));

// Splits into short and long arrays, kept apart from each other.
const parts = "alpha,beta,gamma,delta,epsilon,zeta,eta,theta".split(",");
const more = "a b c d e f g h i j k l".split(" ");
parts.push("omega");
show("split", parts);
show("more", more);
show("raw", String.raw({ raw: "abc" }, 1, 2));

// Key order: integer keys ascending, then strings in insertion order, then
// symbols; functions lead with length and name.
const o = { b: 1, 10: 2, a: 3, 2: 4, [Symbol.iterator]: 5 };
show("keys", Object.keys(o));
show("ownnames", Object.getOwnPropertyNames(o));
const f = (x, y) => {};
f.extra = 1;
f[3] = 2;
show("fnames", Object.getOwnPropertyNames(f));
const arr = [5, 6];
arr.k = 1;
show("arrnames", Object.getOwnPropertyNames(arr));
const wide = {};
for (let i = 0; i < 40; i++) wide["k" + i] = i;
wide[7] = "seven";
const ks = Object.keys(wide);
show("widekeys", [ks.length, ks[0], ks[1], ks[40]]);
const ents = Object.entries(wide);
ents[0][1] = "changed";
show("wideents", [ents.length, ents[0], ents[1], ents[40]]);
show("smallents", Object.entries({ x: 1, y: 2 }));
let n = 0;
for (const k in wide) n++;
show("forin", n);
