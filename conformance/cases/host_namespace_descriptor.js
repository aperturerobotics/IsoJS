// host: fixture
const ns = host.ns
const t = (n, f) => { try { console.log(n, String(f())) } catch (e) { console.log(n, 'threw', e.name, e.message) } }
t('define', () => Object.defineProperty({}, 'x', ns))
t('define tools', () => Object.defineProperty({}, 'x', ns.tools))
t('defines', () => Object.defineProperties({}, { x: ns.tools }))
t('create', () => Object.create(null, { x: ns }))
t('value field', () => typeof Object.defineProperty({}, 'x', { value: ns.tools.echo }).x)
