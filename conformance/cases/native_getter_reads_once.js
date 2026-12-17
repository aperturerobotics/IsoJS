// A program getter a built-in reads runs once per receiver and key within
// one built-in call, and again in the next call.
let reads = 0
let n = 0
const a = { get [Symbol.toStringTag]() { reads++; return 'T' + ++n } }
console.log([a, a].join(), reads)
console.log([a, a].join(), reads)

// Another receiver reaching the same getter runs it again.
const b = Object.create(a)
console.log([a, b, a, b].join(), reads)

// A callback is a call of its own, so each runs the getter.
console.log([a, a, a].map(Object.prototype.toString.call, Object.prototype.toString), reads)

// A nested call from program code runs in a call of its own.
console.log([1, 2].map(() => [a, a].join(';')).join('|'), reads)

// Program code reads a getter every time.
console.log(String(a), String(a), reads)

// An error's message getter.
const e = new Error('m')
Object.defineProperty(e, 'message', { get() { reads++; return 'gm' } })
console.log([e, e, e].join(), reads)

// toJSON read by JSON.stringify for each element.
let tj = 0
const j = { get toJSON() { tj++; return undefined }, v: 1 }
console.log(JSON.stringify([j, j, { k: j }]), tj)

// Object.assign copies an enumerable getter's value from each source.
let as = 0
const s = { get x() { as++; return as } }
console.log(JSON.stringify(Object.assign({}, s, s)), as)

// A getter that throws is not remembered.
let t = 0
const bad = { get [Symbol.toStringTag]() { t++; throw new Error('no ' + t) } }
try { [bad, bad].join() } catch (err) { console.log(err.message, t) }
try { [bad, bad].join() } catch (err) { console.log(err.message, t) }

// Object.values and entries read each getter as program code does.
let ve = 0
const vs = { get x() { ve++; return ve } }
console.log(JSON.stringify([Object.values(vs), Object.entries(vs)]), ve)

// One descriptor object read twice by defineProperties.
let dv = 0
const d = { get value() { dv++; return dv }, enumerable: true }
const dp = Object.defineProperties({}, { p: d, q: d })
console.log(dp.p, dp.q, dv)

// A thenable's then getter, and iterator results' done and value.
let th = 0
const tn = { get then() { th++; return (r) => r(th) } }
console.log('then', await Promise.all([tn, tn]), th)
let rv = 0
const res = { get done() { rv++; return rv > 2 }, get value() { rv++; return rv } }
const it = { [Symbol.iterator]() { return { next: () => res } } }
console.log(Array.from(it), rv)
