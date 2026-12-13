// Behaviors the reference url crate has beyond the WHATWG parser: ".." keeps
// a drive letter segment in any scheme, a relative backslash is a slash in
// any scheme, exactly "//" starts an authority, and "file://" with an empty or
// localhost host drops leading empty segments and keeps "C|".
const f = (s, b) => { try { return new URL(s, b).href } catch (e) { return "ERR" } }
console.log(f("http://a/C:/.."), f("http://a/x/C:/.."), f("foo:/C:/.."), f("http://a/C:/../x"), f("http://a/C:x/.."))
console.log(f("..", "http://a/C:/x"), f("..", "file:///C|/a"), f("file:///C|/.."), f("http://a/C:/./.."))
console.log(f("///x", "http://a/b"), f("\\x\\y", "foo://h/a/"), f("\\\\h2/x", "foo://h/a"), f("//x", "foo:/a"))
console.log(f("file:////C|/x"), f("file:////x"), f("file://localhost//x"), f("file:////"), f("file://h//a"), f("file://h//C|/x"))
console.log(f("http://a/'\"<>`{}|^"))
const g = (b, p) => { const u = new URL(b); u.pathname = p; return u.href }
console.log(g("http://a/C:/b", "/C:/.."), g("file:///x", "//a//b"), g("file:///x", "//C|/y"), g("file:///x", "/./C|/y"), g("foo:/b", "//x"))
const h = new URL("http://a/"); h.host = "b:99999"
const k = new URL("http://a:8080/"); k.host = "b:"
console.log(h.href, k.href)
