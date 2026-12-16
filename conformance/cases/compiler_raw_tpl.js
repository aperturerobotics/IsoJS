console.log(String.raw`\u{` + "x")
const t = (s) => s.raw[0]
console.log(t`\x`)
