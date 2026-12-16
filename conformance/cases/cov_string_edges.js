try { console.log(String.raw({ raw: { length: 3, 0: "a", 1: "b", 2: "c" } }, 1, 2, 3), String.raw({ raw: [] }), String.raw({ raw: "xyz" }, "-")) } catch (e) { console.log(e.name, e.message) }
try { String.raw({}) } catch (e) { console.log(e.name, e.message) }
try { console.log(String.raw({ raw: { length: 1e9 } }).length) } catch (e) { console.log(e.name, e.message) }
try { console.log("abc".charCodeAt(5), "abc".charCodeAt(-1), "abc".at(-4), "abc".at(1.7), "".at(0), "abc".codePointAt(9)) } catch (e) { console.log(e.name, e.message) }
try { console.log("abcabc".indexOf("c", 4), "abc".indexOf("", 9), "abc".lastIndexOf("", -1), "abc".lastIndexOf("zz"), "aaa".lastIndexOf("aa", 0), "abc".includes(""), "😀a😀".indexOf("😀", 1)) } catch (e) { console.log(e.name, e.message) }
try { console.log("abc".substring(2, 0), "abc".substr(-2, 1), "abc".substr(1, -1), "abc".slice(2, 1), "😀x".substring(1)) } catch (e) { console.log(e.name, e.message) }
try { console.log("İ".toLowerCase(), "ß".toUpperCase(), "ǅ".toLowerCase(), "\ud800".toUpperCase().length, "Σσς".toLowerCase(), "ΑΣ".toLowerCase()) } catch (e) { console.log(e.name, e.message) }
try { console.log("a,b,,c".split(",", 2), "abc".split(""), "abc".split("", 0), "".split(""), "".split(","), "a😀b".split(""), "abc".split(undefined, 1), "abc".split({ [Symbol.split]: undefined, toString() { return "b" } })) } catch (e) { console.log(e.name, e.message) }
try { console.log("abc".split("", -1).length) } catch (e) { console.log(e.name, e.message) }
try { console.log("x".repeat(2 ** 24)) } catch (e) { console.log(e.name, e.message) }
try { console.log("x".padStart(2 ** 25).length) } catch (e) { console.log(e.name, e.message) }
try { console.log("abc".replace("b", "$&$&$`$'$$"), "abc".replace("b", (m, i, s) => m + i + s), "aaa".replaceAll("a", "$&b"), "abc".replace("z", "y"), "ab".replaceAll("", "-")) } catch (e) { console.log(e.name, e.message) }
try { console.log("a".localeCompare("b"), "a".localeCompare("A", "en", { sensitivity: "base" }), "ä".localeCompare("a", "de"), "a".localeCompare()) } catch (e) { console.log(e.name, e.message) }
try { console.log("\u1E9B\u0323".normalize("NFKD").length, "x".normalize(undefined)) } catch (e) { console.log(e.name, e.message) }
try { console.log("x".normalize("nfc")) } catch (e) { console.log(e.name, e.message) }
try { console.log([..."a😀\ud800b"].length, String.prototype[Symbol.iterator].call(5).next()) } catch (e) { console.log(e.name, e.message) }
try { String.prototype[Symbol.iterator].call(null) } catch (e) { console.log(e.name, e.message) }
try { console.log(String.fromCodePoint(0x1F600, 65), String.fromCharCode(0x10041, 66.9), String.fromCodePoint()) } catch (e) { console.log(e.name, e.message) }
try { String.fromCodePoint(-1) } catch (e) { console.log(e.name, e.message) }
try { String.fromCodePoint(1.5) } catch (e) { console.log(e.name, e.message) }
try { console.log("abc".isWellFormed(), "a\ud800".isWellFormed(), "a\ud800".toWellFormed().charCodeAt(1), "a\udc00b".toWellFormed().length) } catch (e) { console.log(e.name, e.message) }
