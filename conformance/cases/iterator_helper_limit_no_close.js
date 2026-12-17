// limits: strings=2000
const out = []
const src = {next() { out.push('n' + out.length + 'x'); return {done: false, value: 1} }, return() { console.log('ret'); return {} }}
for (const x of Iterator.from(src).map(x => x)) {}
