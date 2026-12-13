// A special URL's host goes through UTS #46 domain to ASCII, then the IPv4
// parser when its last label is a number.
const host = (s) => { try { return new URL(s).hostname } catch (e) { return e.name } }
console.log(host("http://ÉXAMPLE.com"), host("http://faß.de"), host("http://😀.com"))
console.log(host("http://ｅｘａｍｐｌｅ。com"), host("http://a­b.com"), host("http://%41.com"))
console.log(host("http://xn--a.com"), host("http://a_b-.com"), host("http://ab--c.com"))
console.log(host("http://0x7f.1"), host("http://127.1"), host("http://2130706433"), host("http://0177.0.0.1"))
console.log(host("http://256.256.256.256"), host("http://1.2.3.4.5"), host("http://foo.09"), host("http://1.2.3.4."))
console.log(new URL("http://日本.jp/路径").href)
const u = new URL("http://a.com")
u.hostname = "Ünï.org"
console.log(u.href, URL.canParse("http://xn--a"))
