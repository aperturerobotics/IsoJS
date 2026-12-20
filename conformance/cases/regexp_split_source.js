// Split pieces over ASCII, wide and astral text, and the source a RegExp
// formats on first read.
const out=[]
out.push(JSON.stringify('a, b;c  d'.split(/[,;\s]+/)), JSON.stringify('héllo wörld ü'.split(/\s/)), JSON.stringify('a😀b😀'.split(/😀/u)))
out.push(JSON.stringify(''.split(/x/)), JSON.stringify('abc'.split(/(?:)/)), JSON.stringify('abc'.split(/b/, 1)), JSON.stringify('xax'.split(/x/)))
out.push(/a\/b/.source, String(/[/]/), new RegExp('\n').source, new RegExp('').source, RegExp('a/b','g').toString())
const r=/x/g; out.push(structuredClone(r).source, r.flags)
try { 'a'.replaceAll(/q/, '') } catch (e) { out.push(e.constructor.name) }
console.log(out.join(' | '))
