// A super read of a copied built-in accessor serves a primitive this as
// psychoscript does: the companion refuses every receiver it was not made for.
const sz = Object.getOwnPropertyDescriptor(Map.prototype, "size")
class A {}
Object.defineProperty(A.prototype, "k", sz)
class B extends A { m() { return super.k } }
const m = B.prototype.m
try { console.log(m.call(1)) } catch (e) { console.log(e.message) }
try { const v = m.call("s"); console.log(v, v === undefined, [v]) } catch (e) { console.log(e.message) }
try { console.log(m.call(new Map([[1, 2]]))) } catch (e) { console.log(e.message) }
try { console.log(m.call({})) } catch (e) { console.log(e.message) }
