let p = Promise.resolve(1)
const t = (n, f) => { try { console.log(n, f()) } catch (e) { console.log(n, 'threw', e.name, e.message) } }
t('set', () => { p.u = 1; p.v = 2; return Object.keys(p).join() })
t('dp', () => { Object.defineProperty(p, 'a', {value: 1, writable: false, enumerable: true, configurable: false}); return p.a })
t('assign', () => { Object.assign(p, {a: 5}); return JSON.stringify(Object.getOwnPropertyDescriptor(p, 'a')) })
t('assign2', () => { let q = Promise.resolve(); Object.assign(q, {a: 1, b: 2}); Object.defineProperty(q, 'b', {writable: false}); Object.assign(q, {b: 7}); return JSON.stringify(Object.getOwnPropertyDescriptor(q, 'b')) })
t('assign3', () => { let q = Promise.resolve(); Object.assign(q, {a: 1, b: 2}); Object.defineProperty(q, 'c', {value: 3, writable: false, enumerable: true, configurable: false}); Object.assign(q, {c: 9}); return JSON.stringify(Object.getOwnPropertyDescriptor(q, 'c')) + Object.keys(q) })
t('assign4', () => { let q = Promise.resolve(); Object.assign(q, {a: 1, b: 2}); Object.defineProperty(q, 'c', {get() { return 1 }, enumerable: true, configurable: false}); Object.assign(q, {c: 9}); return JSON.stringify(Object.getOwnPropertyDescriptor(q, 'c')) + Object.keys(q) })
