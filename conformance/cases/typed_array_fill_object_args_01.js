const ta = new Uint8Array(4)
try { ta.fill(7, { valueOf() { console.log("start"); return 1 } }, { valueOf() { console.log("end"); return 3 } }); console.log([...ta].join()) } catch (e) { console.log("caught", e.name, e.message) }
try { ta.fill(9, { valueOf() { throw new Error("boom") } }); console.log([...ta].join()) } catch (e) { console.log("caught", e.name, e.message) }
try { ta.fill({ valueOf() { console.log("value"); return 5 } }); console.log([...ta].join()) } catch (e) { console.log("caught", e.name, e.message) }
try { ta.fill(9, { valueOf() { null.x } }); console.log([...ta].join()) } catch (e) { console.log("caught", e.name, e.message) }
