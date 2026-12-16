try { new RegExp("(a)".repeat(70000)); console.log("ok") } catch (e) { console.log(e.name, e.message) }
try { new RegExp("a".repeat(200000) + "|b"); console.log("ok2") } catch (e) { console.log(e.name, e.message) }
try { console.log(new RegExp("(?:".repeat(500) + "a" + ")".repeat(500)).test("a")) } catch (e) { console.log(e.name, e.message) }
