// psychoscript's own string tests as a case: no-op trim, case, slice and
// substring calls return their input, and appending to a string built with +=
// must not change a value an earlier no-op call returned. Also array search
// over equal strings built at run time.
const lower = 'hello_world_123'
const upper = 'HELLO_WORLD_123'
const noop = [lower.trim(), lower.trimStart(), lower.trimEnd(), lower.toLowerCase(), lower.slice(0), lower.substring(0), lower.substr(0), upper.toUpperCase()]

let b = 'alpha'
for (let i = 0; i < 32; i++) b += 'a'
const t = [b.trim(), b.trimStart(), b.trimEnd(), b.toLowerCase(), b.slice(0), b.substring(0), b.substr(0)]
b += '_MUTATED'
const aliased = [...t.map((s) => s.endsWith('_MUTATED')), b.endsWith('_MUTATED'), t.every((s) => s === t[0]), t[0].length, b.length]

// The same through a lower and an upper builder, each no-op call taken while
// the builder is open, then the builder appended to again.
let low = 'builder_lower'
for (let i = 0; i < 8; i++) low += '_x'
const lows = [low.trim(), low.trimStart(), low.trimEnd(), low.toLowerCase(), low.slice(0), low.substring(0), low.substr(0)]
low += '!'
let up = 'BUILDER_UPPER'
for (let i = 0; i < 8; i++) up += '_X'
const ups = up.toUpperCase()
up += '!'
const builders = [lows.map((s) => s.endsWith('!')), low.endsWith('!'), ups.endsWith('!'), up.endsWith('!'), ups]

const s = 'he' + 'llo'
const search = [['world', s].includes('hello'), ['world', s].indexOf('hello'), ['world', s].lastIndexOf('hello'), [NaN].lastIndexOf(NaN), [NaN].includes(NaN)]
return [noop, aliased, builders, search]
