// for-of over generators the loop resumes in place, long enough to cross
// the step budget's ticks, with yields whose value the generator drops,
// uses or delegates, and a generator nested in another's loop.
function* count(n) { for (let i = 0; i < n; i++) yield i }
let s = 0
for (const x of count(200000)) s += x
console.log('sum', s)

function* drop() { let i = 0; while (i < 3) { yield i++ } }
const dropped = []
for (const x of drop()) dropped.push(x)
console.log('drop', dropped.join(','))

function* echo() { const got = []; for (let i = 0; i < 3; i++) got.push(yield i); return got }
const e = echo()
const seen = []
for (const x of e) seen.push(x)
console.log('echo', seen.join(','), JSON.stringify(e.next()))

function* inner(n) { for (let i = 0; i < n; i++) yield 'i' + i; return 'done' }
function* outer() { const r = yield* inner(3); yield r; for (let k = 0; k < 2; k++) yield* inner(2) }
const delegated = []
for (const x of outer()) delegated.push(x)
console.log('delegate', delegated.join(','))

function* pairs(n) { for (const a of count(n)) for (const b of count(a)) yield a * 10 + b }
let total = 0
let n = 0
for (const p of pairs(60)) { total += p; n++ }
console.log('pairs', n, total)

let caught = ''
function* bad() { yield 1; yield 2; null.x }
try { for (const x of bad()) caught += x } catch (err) { caught += ':' + err.constructor.name }
console.log('throw', caught)
