// file is a special scheme: drive letters, hosts, localhost and base
// inheritance follow the URL parser's file states.
const f = (s, b) => { try { return new URL(s, b).href } catch (e) { return "ERR" } }
console.log(f("file:///C|/"), f("file://C|/x"), f("file:c:\\foo\\bar"), f("file:/C|\\x"), f("file://loCalHost/x"))
console.log(f("file:/C|"), f("file:C|"), f("file:C|/.."), f("file:/C:/.."), f("file://C:"), f("file://C:/.."))
console.log(f("C|/x", "file:///D:/a"), f("/C|/x", "file:///D:/a"), f("x", "file:///C:"), f("//", "file:///C:/a"), f("///x", "file://h/a"))
console.log(f("/x", "file:///C|/a"), f("x", "file://h/C:/a"), f("//h2/x", "file:///C:/a"), f("\\\\h2\\x", "file:///a"))
console.log(f("file:?q"), f("file:#f"), f("file:", "file:///a/b?q"), f("file://host/C:/x"), f("//h/D:", "file:///C:/a"))
const u = new URL("file:///C:/x"); u.pathname = "/D|/y"
const v = new URL("file://h/x"); v.hostname = ""
const w = new URL("file://h/x"); w.host = "localhost:"
const x = new URL("file:///x"); x.port = "8"
const y = new URL("http://u@a/"); y.protocol = "file"
console.log(u.href, v.href, w.href, x.href, y.href)
