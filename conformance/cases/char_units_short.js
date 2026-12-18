// Single characters of non ASCII strings by index, charAt, at and for of,
// across two and three byte UTF 8, Hangul, surrogate pairs and lone halves.
const out = [];
const s = "aé中한ÿĀ�😀b\uD83Dx\uDE00￿";
for (let i = 0; i < s.length; i++) {
  const c = s[i];
  out.push(JSON.stringify(c), c.length, c.charCodeAt(0), c === s.charAt(i), c === s.at(i), encodeURIComponent(c.replace(/[\uD800-\uDFFF]/g, "?")));
}
const pts = [];
for (const c of s) pts.push(c);
out.push(pts.length, JSON.stringify(pts), pts.map(c => c.codePointAt(0)).join(","));
out.push([...s].join("") === s, Array.from("é中😀").length, s[1] + s[2] === "é中", s[7] + s[8] === "😀");
const m = new Map();
for (const c of "ééé中中😀") m.set(c, (m.get(c) || 0) + 1);
out.push(JSON.stringify([...m]));
console.log(out.join("\n"));
