const t = (f, s) => { try { return f(s) } catch (e) { return e.name + ": " + e.message } }
for (const s of ["a\uD800", "\uDC00b", "\u{10FFFF}", "x\u{10FFFF}y😀", "\u{10FFFF}\uD800"])
  console.log(t(encodeURIComponent, s), t(encodeURI, s))
console.log(decodeURIComponent(encodeURIComponent("\u{10FFFF}q")) === "\u{10FFFF}q", decodeURI("%F4%8F%BF%BF").length)
