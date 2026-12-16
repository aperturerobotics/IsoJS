function r() { return [0].map(r) }
try { r() } catch (e) { console.log(e.name, e.message) }
const o = { get x() { return this.x } }
try { o.x } catch (e) { console.log(e.name) }
