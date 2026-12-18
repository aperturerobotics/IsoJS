// + with a string and a number formats the number on either side: safe
// integers take the direct digit path, other numbers the general one.
const nums = [0, -0, 7, -7, 42, 1000, -123456, 9007199254740991, -9007199254740991, 9007199254740992, 1e21, 1.5, -0.25, NaN, Infinity, -Infinity, 1e-7]
const texts = ["", "k", "ab", "é", "😀", "0"]
const right = (x, s) => x + s
const left = (s, x) => s + x
const out = []
for (const x of nums) out.push(texts.map(s => right(x, s) + "|" + left(s, x)).join(","))
let acc = ""
for (let i = 0; i < 300; i++) acc = (i % 7) + acc.slice(0, 20)
out.push(acc)
const keys = []
for (let i = -3; i < 300; i += 37) keys.push(i + "", i + "x", "x" + i)
out.push(keys.join(" "))
const o = {}
for (let i = 0; i < 5; i++) o[i + ""] = i
out.push(JSON.stringify(o), (5 + "").length, (12 + "") === "12", typeof (3 + ""))
function localSum(n) {
  let s = "t", t = ""
  for (let i = 0; i < n; i++) {
    let k = i * 3
    t = k + s
    s = s.length > 6 ? "t" : s + "u"
  }
  return t
}
out.push(localSum(50), localSum(301))
console.log(out.join("\n"))
