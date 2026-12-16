const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const j = (x) => JSON.stringify(x)
const log = []
// A source whose results read done and value through getters, with a return that logs.
const src = (n, extra = {}) => {
  let i = 0
  return Object.assign(Object.create(Iterator.prototype), {
    next() { i++; return i > n ? { get done() { log.push('d' + i); return true } } : { get done() { return false }, get value() { log.push('v' + i); return i } } },
    return() { log.push('ret'); return {} },
  }, extra)
}
console.log(j(src(3).map((x) => x * 2).toArray()), j(log.splice(0)))
console.log(j(src(5).take(2).toArray()), j(log.splice(0)), j(src(4).drop(2).toArray()), j(log.splice(0)))
console.log(j(src(3).filter((x) => x !== 2).toArray()), src(3).some((x) => x > 5), src(3).every((x) => x > 0), src(3).find((x) => x === 9), src(3).reduce((a, b) => a + b), j(log.splice(0)))
// flatMap over inner iterators with getter results, a getter for next, a getter for Symbol.iterator and generators.
const inner = (k) => ({ i: 0, next() { this.i++; return this.i > k ? { done: true } : { get done() { return false }, get value() { return 'i' + this.i } } }, [Symbol.iterator]() { return this } })
console.log(j(src(2).flatMap((x) => inner(x)).toArray()), j(log.splice(0)))
const nextGetter = (k) => { let n = 0; return { get next() { log.push('getnext'); return () => (n++ < k ? { value: n, done: false } : { done: true }) } } }
console.log(j(src(2).flatMap((x) => ({ [Symbol.iterator]() { return nextGetter(x) } })).toArray()), j(log.splice(0)))
const symGetter = (k) => ({ get [Symbol.iterator]() { log.push('getsym'); return function () { return inner(k) } } })
console.log(j(src(2).flatMap((x) => symGetter(x)).toArray()), j(log.splice(0)))
function* g(k) { for (let i = 0; i < k; i++) yield 'g' + i }
console.log(j(src(2).flatMap((x) => g(x)).toArray()), j([1, 2].values().flatMap((x) => g(x)).toArray()), j(log.splice(0)))
console.log(t(() => src(2).flatMap(() => 5).toArray()), t(() => src(2).flatMap(() => ({ [Symbol.iterator]: 5 })).toArray()), t(() => src(2).flatMap(() => ({ [Symbol.iterator]() { return 5 } })).toArray()), j(log.splice(0)))
// A throwing inner iterator or mapper closes the source.
console.log(t(() => src(3).flatMap(() => ({ [Symbol.iterator]() { return { next() { throw new Error('inner') } } } })).toArray()), t(() => src(3).flatMap(() => (function* () { throw new Error('gen') })()).toArray()), t(() => src(3).map(() => { throw new Error('cb') }).toArray()), j(log.splice(0)))
console.log(t(() => src(3).flatMap(() => ({ [Symbol.iterator]() { return { next() { return 5 } } } })).toArray()), t(() => src(3).flatMap(() => ({ [Symbol.iterator]() { return { get next() { throw new Error('gn') } } } })).toArray()), j(log.splice(0)))
// return() on a helper before, during and after iteration, through getters and bad results.
const h1 = src(3).map((x) => x)
console.log(j(h1.return()), j(h1.next()), j(log.splice(0)))
const h2 = src(3).map((x) => x); h2.next()
console.log(j(h2.return()), j(h2.return()), j(log.splice(0)))
const h3 = src(3, { return: 5 }).map((x) => x); h3.next()
console.log(t(() => h3.return()), j(log.splice(0)))
const h4 = src(3, { return() { return 1 } }).map((x) => x); h4.next()
console.log(t(() => h4.return()))
const h5 = src(3, { get return() { log.push('getret'); return () => ({}) } }).map((x) => x); h5.next()
console.log(j(h5.return()), j(log.splice(0)))
const h6 = src(3, { return: undefined }).filter(() => true); h6.next()
console.log(j(h6.return()))
const h7 = src(3, { return() { return 1 } }).map((x) => x)
console.log(t(() => h7.return()))
const h8 = src(3, { get return() { log.push('gr8'); return undefined } }).map((x) => x)
console.log(j(h8.return()), j(log.splice(0)))
const fm = src(3).flatMap((x) => inner(2)); fm.next()
console.log(j(fm.return()), j(log.splice(0)))
const fm2 = src(3).flatMap((x) => ({ [Symbol.iterator]() { return { next() { return { done: false, value: 1 } }, return() { log.push('inret'); return 3 } } } })); fm2.next()
console.log(t(() => fm2.return()), j(log.splice(0)))
const fm3 = src(3).flatMap((x) => ({ [Symbol.iterator]() { return { next() { return { done: false, value: 1 } }, get return() { log.push('ginret'); return () => ({}) } } } })); fm3.next()
console.log(j(fm3.return()), j(log.splice(0)))
const fm4 = src(3).flatMap((x) => g(3)); fm4.next()
console.log(j(fm4.return()), j(fm4.next()), j(log.splice(0)))
// A helper re-entered from its own callback.
let self
self = src(3).map((x) => t(() => self.next()))
console.log(j(self.next()))
let self2
self2 = src(3).map((x) => t(() => self2.return()))
console.log(j(self2.next()), j(log.splice(0)))
// Non-object results and next methods on the direct path.
console.log(t(() => Iterator.from({ next() { return 5 } }).map((x) => x).next()), t(() => Iterator.from({ next: 5 }).toArray()), t(() => Iterator.prototype.map.call({ next() { return { done: true } } }, (x) => x).toArray()), t(() => Iterator.prototype.map.call(5, (x) => x)), t(() => Iterator.prototype.toArray.call({ next() { return 1 } })))
// Iterator.from with a getter for Symbol.iterator, a non-callable or bad method, and a string.
console.log(j(Iterator.from({ get [Symbol.iterator]() { log.push('fromsym'); return function () { return inner(2) } } }).toArray()), j(log.splice(0)), t(() => Iterator.from({ [Symbol.iterator]: 5 })), t(() => Iterator.from({ [Symbol.iterator]() { return 5 } })), t(() => Iterator.from({ get [Symbol.iterator]() { return 5 } })), t(() => Iterator.from({ get [Symbol.iterator]() { throw new Error('gs') } })), t(() => Iterator.from({ get [Symbol.iterator]() { return () => 7 } })), j(Iterator.from('ab').toArray()), t(() => Iterator.from(5)), j(Iterator.from({ get [Symbol.iterator]() { return undefined }, next() { return { done: true } } }).toArray()))
console.log(j(Iterator.from({ get [Symbol.iterator]() { return function () { return { next() { return { done: false, get value() { return 'gv' } } }, return() { return {} } } } } }).take(2).toArray()))
// Built-in iterators stepped directly, including typed arrays and URL search params.
console.log(j(new Uint8Array([1, 2]).values().map((x) => x * 2).toArray()), j(new URLSearchParams('a=1&b=2').keys().map((x) => x + '!').toArray()), j(new Headers({ a: '1' }).entries().take(1).toArray()), j('ab'[Symbol.iterator]().drop(1).toArray()), j(new Map([[1, 2]]).keys().flatMap((x) => [x, x]).toArray()))
const it8 = new Uint8Array([1]).values(); it8.next(); it8.next()
console.log(j(it8.next()), j(it8.map((x) => x).toArray()))
// take and drop limits.
console.log(j(src(3).take(0).toArray()), j(log.splice(0)), t(() => src(1).take(-1)), t(() => src(1).drop(NaN)), j(src(2).drop(Infinity).toArray()), j(src(3).take(Infinity).toArray()), j(log.splice(0)))
// Getter throws while flatMap opens or closes an inner iterator leave the source open; next, done and value throws close it.
{
const src = () => { let i = 0; return Object.assign(Object.create(Iterator.prototype), { next() { return i++ < 3 ? { value: i, done: false } : { done: true } }, return() { log.push('ret'); return {} } }) }
const innerRes = (r) => ({ [Symbol.iterator]() { return { next() { return r } } } })
console.log(t(() => src().flatMap(() => innerRes({ get done() { throw new Error('gd') } })).toArray()), j(log.splice(0)))
console.log(t(() => src().flatMap(() => innerRes({ done: false, get value() { throw new Error('gv') } })).toArray()), j(log.splice(0)))
console.log(t(() => src().flatMap(() => ({ get [Symbol.iterator]() { throw new Error('gs') } })).toArray()), j(log.splice(0)))
console.log(t(() => src().flatMap(() => ({ get next() { throw new Error('gn') } })).toArray()), j(log.splice(0)))
console.log(t(() => src().flatMap(() => ({ [Symbol.iterator]() { return { get next() { throw new Error('gn2') } } } })).toArray()), j(log.splice(0)))
console.log(t(() => src().flatMap(() => ({ [Symbol.iterator]() { return { next: 5 } } })).toArray()), j(log.splice(0)))
console.log(t(() => src().flatMap(() => ({ [Symbol.iterator]() { return { next() { throw new Error('nx') } } } })).toArray()), j(log.splice(0)))
const bad = (r) => Object.assign(Object.create(Iterator.prototype), { next() { return r }, return() { log.push('ret'); return {} } })
console.log(t(() => bad({ get done() { throw new Error('od') } }).map((x) => x).toArray()), j(log.splice(0)))
console.log(t(() => bad({ done: false, get value() { throw new Error('ov') } }).map((x) => x).toArray()), j(log.splice(0)))
const fm = src().flatMap(() => ({ [Symbol.iterator]() { return { next() { return { done: false, value: 1 } }, get return() { throw new Error('gir') } } } })); fm.next()
console.log(t(() => fm.return()), j(log.splice(0)))
console.log(t(() => src().flatMap(() => ({ [Symbol.iterator]() { return { next() { return { done: false, value: 1 } } } } })).map(() => { throw new Error('m2') }).toArray()), j(log.splice(0)))

}
