const t = (f) => { try { return f() } catch (e) { return [e.name, e.message] } }
// Name paths no other case ran in psychoscript, found by its line coverage:
// the collation option's names (a -u-co- keyword takes another path), the
// hourCycle option's values, URL's protocol, username and password, the
// callback sites that refuse built-ins marked as not callbacks, and a
// result's own __proto__ key, which the result conversion drops.
const out = []
const words = ['a', 'b', 'ä', 'A', 'ch', 'c', 'h', 'ö', 'o', 'z', '中', '国', '1', '😀']
const cols = ['compat', 'dict', 'emoji', 'eor', 'phonebk', 'phonetic', 'pinyin', 'searchjl', 'stroke', 'trad', 'unihan', 'zhuyin', 'standard', 'search', 'bogus']
for (const loc of ['en', 'de', 'zh', 'es', 'ko']) {
  out.push([loc, cols.map((c) => [c, t(() => [...words].sort((x, y) => x.localeCompare(y, loc, { collation: c })).join(''))])])
}
const d = new Date(Date.UTC(2020, 0, 1, 0, 5))
for (const hc of ['h11', 'h12', 'h23', 'h24', 'bogus']) {
  out.push([hc, t(() => d.toLocaleTimeString('en', { timeZone: 'UTC', hourCycle: hc })),
    t(() => d.toLocaleTimeString('ja', { timeZone: 'UTC', hourCycle: hc })),
    t(() => d.toLocaleString('en', { timeZone: 'UTC', hourCycle: hc, hour12: false }))])
}
const u = new URL('https://user:pass@example.com:8080/p?q=1#h')
out.push([u.protocol, u.username, u.password, u.href])
u.protocol = 'http'
u.username = 'üser name'
u.password = 'p@ss:word'
out.push([u.protocol, u.username, u.password, u.href])
u.protocol = 'mailto'
u.username = ''
u.password = ''
out.push([u.protocol, u.username, u.password, u.href])
const f = t(() => new URL('file:///tmp/x'))
out.push(t(() => [f.protocol, f.username, f.password, f.href]), t(() => { f.username = 'x'; return f.href }), t(() => { f.password = 'y'; return f.href }))
out.push(t(() => 'aXa'.replace('X', Symbol)), t(() => 'aXa'.replaceAll(/X/g, Promise.resolve)), t(() => 'aXa'.replace('X', (m) => m + m)))
const log = []
const pat = { toString() { log.push('pattern'); return 'a' } }
out.push(t(() => 'ab'.replace(pat, Symbol)), t(() => 'a'.replaceAll(/a/, Symbol)), t(() => 'a'.replaceAll(/a/, 'b')), log)
const p = t(() => Promise.resolve(1).then(Promise.resolve))
out.push(p instanceof Promise ? await p.then((v) => ['ok', v], (e) => [e.name, e.message]) : p)
out.push(t(() => Promise.resolve(1).then(Symbol)), t(() => Promise.reject(1).catch(Promise.reject)), t(() => Promise.resolve(1).finally(Promise.all)))
out.push(JSON.parse('{"__proto__": 1, "a": 2}'), JSON.parse('{"x": {"__proto__": [3], "b": 4}}'))
return out
