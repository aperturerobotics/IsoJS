// Short concatenation, ASCII case maps and template replace, each at the
// 64 byte boundary and past it, with non-ASCII and surrogate inputs.
const out = [];
const hi = "\uD83D", lo = "\uDE00";
const pairs = [["ab", "cd"], ["é", "x"], [hi, lo], [hi, "x"], ["x", lo], ["a".repeat(20), "b".repeat(12)], ["a".repeat(20), "b".repeat(13)]];
for (const [a, b] of pairs) {
  const c = a + b;
  out.push(JSON.stringify(c), c.length, c.codePointAt(0), c === a + b, [...c].length);
}
const texts = ["", "abc", "ABC", "MiXeD 09 _@[`{", "a".repeat(64), "a".repeat(65), "Z".repeat(64), "z".repeat(63) + "Z", "straße", "ǅx", "ΣΑΣ", hi + "a"];
for (const t of texts) {
  const u = t.toUpperCase(), l = t.toLowerCase();
  out.push(JSON.stringify(u), JSON.stringify(l), u.length, l.length, u === t, l === t, t.toLocaleUpperCase() === u, t.toLocaleLowerCase() === l);
}
const reps = [["hello world", "o", "0", false], ["hello world", "o", "0", true], ["aaa", "a", "$&$&", true], ["abc", "b", "[$`|$']", false], ["abc", "z", "q", true], ["abc", "", "-", true], ["x".repeat(40), "x", "yy", true], ["ab$", "$", "$$", false]];
for (const [s, p, t, all] of reps) {
  const r = all ? s.replaceAll(p, t) : s.replace(p, t);
  out.push(JSON.stringify(r), r.length, r === s);
}
let acc = "";
for (let i = 0; i < 40; i++) acc = (acc + String.fromCharCode(97 + (i % 26))).toUpperCase().toLowerCase();
out.push(acc, acc.length);
const pair = hi + lo, joined = [hi, lo].join("");
out.push(pair === "😀", joined === pair, pair.length, (hi + "x" + lo).length, encodeURIComponent(pair));
console.log(out.join("\n"));
