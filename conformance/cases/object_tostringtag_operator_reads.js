// A program getter for Symbol.toStringTag, an error's name or message is
// read ahead where a built-in can run again, and refused where an
// operator converts inline (accessors.rs prefetch, conversion.rs 268).
const r = (n, f) => { try { console.log(n, f()) } catch (e) { console.log(n, 'threw', e.name, e.message) } }
const o = {get [Symbol.toStringTag]() { return 'L' }}
class C { get [Symbol.toStringTag]() { return 'Q' } }
r('map-cb', () => [o].map(x => '' + x).join())
r('map-cb-call', () => [o].map(x => { Math.abs(1); return '' + x }).join())
r('tmpl-arr', () => `${[o]}`)
r('add-arr', () => '' + [o])
r('prog-ts', () => '' + {toString() { return Object.prototype.toString.call(o) }})
r('valueof-obj', () => '' + Object.assign(new C(), {valueOf() { return {} }}))
r('eq', () => o == '[object L]')
r('lt', () => o < 1)
r('neg', () => -o)
r('mul', () => o * 1)
r('key', () => { const m = {}; m[o] = 1; return Object.keys(m).join() })
r('in', () => o in {})
r('isnan', () => isNaN(o))
r('str-concat', () => 'a'.concat(o))
r('getter-tmpl', () => { const h = {get g() { return `${o}` }}; return Object.assign({}, h).g })
r('json', () => JSON.stringify({[o]: 1}))
r('new-c', () => '' + new C())
r('date', () => typeof new Date(o))
r('arr-join', () => [new C()].join())
r('num', () => Number(o))
r('then', () => { let s; [1].forEach(() => { s = '' + o }); return s })
r('sort', () => [o, o].sort().length)
r('reduce', () => [o].reduce((a, x) => a + x, ''))
let a; try { a = [1]; Object.defineProperty(a, 0, {get() { return 'g' }}) } catch (x) { console.log("setup", x.message) }
r('arr-getter-add', () => '' + a)
r('arr-getter-str', () => String(a))
let e; try { e = new Error('m'); Object.defineProperty(e, 'name', {get() { return 'N' }}) } catch (x) { console.log("setup", x.message) }
r('err-getter-add', () => '' + e)
r('err-getter-str', () => String(e))
let e2; try { e2 = new Error('m'); Object.defineProperty(e2, 'message', {get() { return 'M' }}) } catch (x) { console.log("setup", x.message) }
r('err-msg-add', () => '' + e2)
let j; try { j = [1, 2]; Object.defineProperty(j, 'join', {get() { return () => 'J' }}) } catch (x) { console.log("setup", x.message) }
r('join-getter-add', () => '' + j)
let ts; try { ts = {}; Object.defineProperty(ts, 'toString', {get() { return () => 'T' }}) } catch (x) { console.log("setup", x.message) }
r('ts-getter-add', () => '' + ts)
const nested = [{get [Symbol.toStringTag]() { return 'N' }, toString() { return Object.prototype.toString.call(this) }}]
r('nested-prog', () => '' + nested)
const pv = {valueOf() { return 1 }, get [Symbol.toStringTag]() { return 'P' }}
r('pv-add', () => pv + 1)
r('pv-tmpl', () => `${pv}`)
let fn; try { fn = function () {}; Object.defineProperty(fn, 'name', {get() { return 'F' }}) } catch (x) { console.log("setup", x.message) }
r('fn-add', () => ('' + fn).length)
const tp = {[Symbol.toPrimitive]: Object.prototype.toString, get [Symbol.toStringTag]() { return 'X' }}
r('tp-native', () => '' + tp)
r('arr-mixed', () => '' + [o, {toString() { return 'p' }}])
r('arr-only', () => '' + [o, 1])
r('nested-arr', () => '' + [[o]])
const d = new Date(0); d.toString = function () { return Object.prototype.toString.call(o) }
r('date-prog', () => '' + d)
r('has-own', () => ({}).hasOwnProperty(o))
r('define', () => Object.keys(Object.defineProperty({}, o, {value: 1, enumerable: true})).join())
r('tag-proto', () => { class P { get [Symbol.toStringTag]() { return 'PP' } } class K extends P {} return `${new K()}` })
r('setter-only', () => { const s = {}; Object.defineProperty(s, Symbol.toStringTag, {set(x) {}}); return `${s}` })
const e3 = new Error('m'); Object.defineProperty(e3, 'name', {get() { return 'N' }})
r('err-tmpl', () => `${e3}`)
r('err-arr', () => '' + [e3])
r('err-ts', () => e3.toString())
r('strict-eq', () => o === o)
r('switch', () => { switch (o) { case 'x': return 1 } return 2 })
r('typeof', () => typeof o)
r('incr', () => { let x = o; x++; return x })
r('compound', () => { let x = 'a'; x += o; return x })
r('spread-str', () => [...`${1}`].length)
r('tagged', () => ((s, v) => typeof v)`a${o}`)
