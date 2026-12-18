// Short slices of non-ASCII strings, with surrogate halves, pairs, Hangul
// (whose UTF-8 lead byte is a surrogate's), and the 21 unit limit.
const out = [];
const s = "aé中한😀b" + "é".repeat(30) + "\uD83Dx\uDE00";
const n = s.length;
for (let i = 0; i < n; i += 3) {
  for (const w of [1, 2, 3, 20, 21, 22]) {
    const a = s.slice(i, i + w), b = s.substring(i, i + w), c = s.substr(i, w);
    out.push(JSON.stringify(a), a.length, a === b, a === c, encodeURIComponent(a.replace(/[\uD800-\uDFFF]/g, "?")));
  }
}
out.push(s.slice(4, 6) === "😀", s.slice(4, 5) + s.slice(5, 6) === "😀", s.slice(3, 4) === "한", s.slice(-3, -2) === "\uD83D");
const m = new Map();
for (let i = 0; i < n; i++) m.set(s.slice(i, i + 1), i);
out.push(m.size, [...m.keys()].join(",").length);
console.log(out.join("\n"));
