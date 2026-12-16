const t = (f) => { try { return f() } catch (e) { return e.message } }
const log = []
// Updates and compound assignments through members evaluate the object and key once.
const uo = { k: 1 }
const uf = () => { log.push('f'); return uo }
const ug = () => { log.push('g'); return { toString() { log.push('ts'); return 'k' } } }
uf()[ug()]++
++uf()[ug()]
uf()[ug()] += 1
uf().k++
const po = { set p(v) { log.push('set') } }
;(log.push('obj'), po).p = (log.push('rhs'), 1)
;(log.push('obj2'), uo).k ||= (log.push('never'), 0)
console.log(log.splice(0).join(' '), uo.k)
// A nullish base fails before the key converts and before the right side runs.
const ko = { toString() { log.push('ks'); return 'k' } }
const n = null
const r = [t(() => n[ko]), log.splice(0).join(''), t(() => { n[ko] = 1 }), log.splice(0).join(''), t(() => { n[ko]++ }), log.splice(0).join(''), t(() => { n[ko] += 1 }), log.splice(0).join(''), t(() => { n[ko] ||= 1 }), log.splice(0).join(''), t(() => { delete n[ko] }), log.splice(0).join('')]
console.log(r.join(' # '))
const sideK = () => { log.push('key'); return ko }
const getO = () => { log.push('obj'); return n }
console.log(t(() => { getO()[sideK()] = (log.push('rhs'), 1) }), log.splice(0).join(' '))
console.log(t(() => { getO()[sideK()] += (log.push('rhs'), 1) }), log.splice(0).join(' '))
const o = { get k() { log.push('get'); return 1 }, set k(v) { log.push('set' + v) } }
const go = () => { log.push('obj'); return o }
go()[sideK()] ||= (log.push('rhs'), 2); go()[sideK()] &&= (log.push('rhs'), 3); go()[sideK()] ??= 4; go().k--; --go()[sideK()]
console.log(log.splice(0).join(' '))
// Members of super read and write through one evaluation of the key.
const sk = () => { log.push('key'); return { toString() { log.push('ts'); return 'v' } } }
class B { get v() { log.push('get'); return 1 } set v(x) { log.push('set' + x) } }
class D extends B {
  m() { super[sk()]++; ++super[sk()]; super[sk()] += (log.push('rhs'), 1); super[sk()] ||= 2; super[sk()] &&= (log.push('rhs'), 3); super[sk()] = (log.push('rhs'), 4); super.v--; return log.splice(0).join(' ') }
}
console.log(new D().m())
