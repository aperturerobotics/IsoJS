// gc: on
let keep = [];
for (let r = 0; r < 4; r++) {
  let tmp = [];
  for (let i = 0; i < 60000; i++) tmp.push("\uD800" + i);
  keep.push(tmp[r]);
  tmp = null;
  for (let i = 0; i < 60000; i++) { const s = "q" + i + "\uDC00"; if (i === r) keep.push(s); }
}
console.log(keep.length, keep.map(s => s.length).join(","), keep[0].charCodeAt(0));
