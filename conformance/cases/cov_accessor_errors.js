try { const { a } = { get a() { throw new Error("ga") } } } catch (e) { console.log(e.name, e.message) }
try { const { ...r } = { get a() { throw new Error("gr") } } } catch (e) { console.log(e.name, e.message) }
try { console.log({ ...{ get a() { throw new Error("gs") } } }) } catch (e) { console.log(e.name, e.message) }
try { Object.assign({}, { get a() { throw new Error("oa") } }) } catch (e) { console.log(e.name, e.message) }
try { Object.assign({ set a(v) { throw new Error("sa") } }, { a: 1 }) } catch (e) { console.log(e.name, e.message) }
try { Symbol.prototype.description } catch (e) { console.log(e.name, e.message) }
try { console.log(Object.getOwnPropertyDescriptor(Symbol.prototype, "description").get.call(Symbol("d"))) } catch (e) { console.log(e.name, e.message) }
try { Object.getOwnPropertyDescriptor(Symbol.prototype, "description").get.call({}) } catch (e) { console.log(e.name, e.message) }
try { Object.getOwnPropertyDescriptor(Map.prototype, "size").get.call({}) } catch (e) { console.log(e.name, e.message) }
try { Object.getOwnPropertyDescriptor(Set.prototype, "size").get.call(new Map()) } catch (e) { console.log(e.name, e.message) }
try { Object.getOwnPropertyDescriptor(RegExp.prototype, "flags").get.call(1) } catch (e) { console.log(e.name, e.message) }
try { Object.getOwnPropertyDescriptor(RegExp.prototype, "source").get.call({}) } catch (e) { console.log(e.name, e.message) }
try { console.log(Object.getOwnPropertyDescriptor(RegExp.prototype, "global").get.call(RegExp.prototype)) } catch (e) { console.log(e.name, e.message) }
try { Object.getOwnPropertyDescriptor(ArrayBuffer.prototype, "byteLength").get.call({}) } catch (e) { console.log(e.name, e.message) }
try { console.log(Object.getOwnPropertyDescriptor(Object.prototype, "__proto__")) } catch (e) { console.log(e.name, e.message) }
try { const o = { get x() { return this.y }, y: 1 }; const c = Object.create(o); c.y = 2; console.log(c.x, Reflect.get(o, "x", { y: 3 })) } catch (e) { console.log(e.name, e.message) }
try { const o = { set x(v) { this.y = v } }; const r = {}; Reflect.set(o, "x", 5, r); console.log(r.y) } catch (e) { console.log(e.name, e.message) }
try { const o = Object.defineProperty({}, "x", { get: undefined, set: undefined, enumerable: true }); console.log(o.x, JSON.stringify(Object.getOwnPropertyDescriptor(o, "x")), { ...o }) } catch (e) { console.log(e.name, e.message) }
try { class A { static get s() { return 1 } get i() { return 2 } } console.log(A.s, new A().i, Object.keys(A.prototype)) } catch (e) { console.log(e.name, e.message) }
