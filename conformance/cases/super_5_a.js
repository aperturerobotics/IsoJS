const o = { get w() { return super.z } }
try { console.log(o.w) } catch (e) { console.log(e.message) }
Object.setPrototypeOf(o, { z: 1 })
try { console.log(o.w) } catch (e) { console.log(e.message) }
