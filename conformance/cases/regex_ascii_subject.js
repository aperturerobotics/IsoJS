// Short ASCII subjects are matched from their bytes; long and non-ASCII
// ones through decoded units. Every path must agree.
const re = /^[a-z]+\d{2,}$/;
console.log(["abc12", "abc", "x999", "Q12", "hello2024", "a1", ""].map((s) => re.test(s)).join());
const g = /(\w)(\d)?/g;
let m, seen = [];
while ((m = g.exec("a1b2c")) !== null) seen.push(m[0] + ":" + m.index + ":" + g.lastIndex + ":" + m[2]);
console.log(seen.join(" "));
const y = /foo/y; y.lastIndex = 3;
console.log(y.test("barfoo"), y.lastIndex, y.test("barfoo"), y.lastIndex);
console.log(/(?<=\$)\d+(\.\d+)?/.exec("cost: $42.50")[0], /(a+)\1/.exec("xaaaay")[0], /\bfox\b/i.test("The FOX ran"));

// The same regex reentered from a replace callback, on other subjects.
const w = /\w+/g;
console.log("one two three".replace(w, (x) => x.replace(w, (y) => y.toUpperCase()) + "(" + "ab cd".match(w).length + ")"));
const inner = /o/;
console.log("foo boo".replace(/o+/g, (x) => String(inner.test("x" + x)) + inner.exec("zzoz").index));

// Numbers, objects and other non-string subjects.
console.log(/\d+/.exec(12345)[0], /ull/.test(null), /^\[object/.test({}), /1,2/.test([1, 2, 3]));

// Long ASCII, just under and over the short limit, and repeated lastIndex scans.
for (const n of [255, 256, 257, 1000]) {
  const s = "x".repeat(n - 3) + "end";
  const gg = /x{2}|end/g; let c = 0, last = -1, mm;
  while ((mm = gg.exec(s)) !== null) { c++; last = mm.index; }
  console.log(n, c, last, /end$/.test(s), s.search(/e/), s.split(/x{50}/).length, s.replace(/x+/, "-").length);
}

// Non-ASCII, surrogates and unicode mode next to ASCII.
console.log(/ö/.test("wörld"), /./u.exec("😀a")[0].length, /^.$/.test("😀"), /^.$/u.test("😀"), "a😀b".split(/(?:)/u).length);
console.log(["café", "cafe"].map((s) => /^caf.$/.test(s)).join(), "héllo".replace(/l/g, "L"));

// matchAll, split and replace on short ASCII text.
console.log([..."a1b22c333".matchAll(/(\d+)/g)].map((x) => x[1] + "@" + x.index).join());
console.log("a,b,,c".split(/,/).join("|"), "a-b_c".split(/[-_]/, 2).join("|"), "abc".split(/(b)/).join("|"));
console.log("aaa".replace(/a/g, "$&$&"), "John Smith".replace(/(\w+)\s(\w+)/, "$2, $1"), "x".replace(/(?<n>x)/, "[$<n>]"));
console.log("abc".replace(/(?:)/g, "-"), "".replace(/^/, "s"), /^$/.test(""), "aXbX".split("X").length);
