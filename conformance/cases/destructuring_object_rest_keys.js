let n = 0
for (let i = 0; i < 20000; i++) { const { a, [i % 2 ? 'b' : 'a']: b, ...r } = { a: i, b: 1, c: 2 }; n += a + b + r.c }
const errs = []
try { const { a } = { get a() { throw new Error('g') } } } catch (e) { errs.push(e.message) }
try { const { [Symbol.iterator]: it, ...q } = [1]; errs.push(typeof it, Object.keys(q).join()) } catch (e) { errs.push(String(e)) }
try { const { x } = null } catch (e) { errs.push(e.constructor.name) }
const k = { toString() { errs.push('tk'); return 'a' } }
const { [k]: v, ...w } = { a: 9, z: 1 }
return [n, errs, v, w]
