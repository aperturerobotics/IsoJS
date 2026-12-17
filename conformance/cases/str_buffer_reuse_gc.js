// gc: on
let out = [];
for (let r = 0; r < 6; r++) {
  let keep = [];
  for (let i = 0; i < 3000; i++) {
    let s = "x" + i;
    for (let j = 0; j < 4; j++) s += "y" + j;
    keep.push(s);
    keep.push("\ud800" + i + "\udc00".repeat(i % 3));
    keep.push(String.fromCharCode(0xd800 + (i % 50)) + "z");
    let w = "\udbff" + r;
    w += "q" + i;
    keep.push(w);
  }
  out.push(keep.length, keep[17].length, keep[2999].length);
  keep = null;
}
let a = "ab";
let b = a + "cd";
let c = b + 5;
let d = 7 + b;
let e = b + "é";
let f = "" + "";
console.log(out.join(), c, d, e, f.length, `${b}${c}`.length);
const parts = [];
for (let i = 0; i < 200; i++) { let t = "k"; t += i; t += "\ud801"; parts.push(t.length); }
console.log(parts.slice(0, 5).join());
