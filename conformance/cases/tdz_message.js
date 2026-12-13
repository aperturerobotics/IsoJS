let r = []
try { x; let x = 1 } catch (e) { r.push(e.message) }
try { (() => y)(); let y = 1 } catch (e) { r.push(e.message) }
const f = () => z
try { f() } catch (e) { r.push(e.message) }
let z = 1
return r
