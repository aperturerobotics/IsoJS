// structuredClone refuses an error whose message or cause is a program
// getter, on the first error it meets and on any after.
const t = (n, f) => { try { console.log(n, f()) } catch (e) { console.log(n, 'threw', e.name, e.message) } }
const log = []
const mk = (m) => { const e = new Error(m); Object.defineProperty(e, 'message', {get() { log.push(m); return 'g' + m }}); return e }
t('clone-two', () => structuredClone([mk('a'), mk('b')]).length)
const both = new Error('x', {cause: 1})
Object.defineProperty(both, 'message', {get() { log.push('msg'); return 'm' }})
Object.defineProperty(both, 'cause', {get() { log.push('cause'); return 2 }})
t('clone-both', () => structuredClone(both).cause)
console.log(log.join())
