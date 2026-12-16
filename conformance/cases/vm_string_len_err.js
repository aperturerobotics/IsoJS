try { "ab".repeat(2 ** 30) } catch (e) { console.log(e.name, e.message) }
try { let s = "x".repeat(2 ** 28); s = s + s + s + s + s + s + s + s } catch (e) { console.log(e.name, e.message) }
