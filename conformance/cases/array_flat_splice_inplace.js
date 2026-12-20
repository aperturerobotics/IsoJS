const show = (label, x) => console.log(label, JSON.stringify(x))
const xs = []
for (let i = 0; i < 6; i++) xs.push([i, [i + 1, [i + 2]]])
show('flat0', xs.flat(0).length)
show('flat1', xs.flat())
show('flat2', xs.flat(2))
show('flatInf', xs.flat(Infinity))
const holes = [1, , [2, , 3], [[4, , 5]]]
show('holes', holes.flat(2))
show('holesLen', holes.flat(2).length)
show('mixed', [[], [[]], 'ab', [null, undefined]].flat(3))
show('flatMap', [1, 2, 3].flatMap(x => [x, [x * 10]]))
show('flatMapScalar', [1, 2, 3].flatMap(x => x * 2))
show('flatMapEmpty', [1, 2, 3].flatMap(() => []))
show('flatMapIdx', ['a', 'b'].flatMap((x, i) => [x, i]))
const u = []
for (let i = 0; i < 40; i++) u.unshift(i)
show('unshift', u)
show('unshiftLen', u.unshift(-1, -2, -3))
show('unshiftHead', u.slice(0, 5))
show('unshiftNone', [1, 2].unshift())
const s = []
for (let i = 0; i < 30; i++) s.push(i)
show('del', s.splice(3, 4))
show('afterDel', s)
show('grow', s.splice(2, 1, 'a', 'b', 'c', 'd'))
show('afterGrow', s)
show('same', s.splice(0, 2, 'x', 'y'))
show('shrinkEnd', s.splice(-3))
show('afterShrink', s)
show('insertEnd', s.splice(s.length, 0, 'e1', 'e2'))
show('afterInsertEnd', s.slice(-4))
show('all', s.splice(0))
show('empty', s)
show('intoEmpty', s.splice(0, 0, 1, 2, 3))
show('afterInto', s)
const t = [1, 2, 3, 4, 5]
for (let i = 0; i < 20; i++) { t.splice(1, 0, i); t.splice(3, 1) }
show('churn', t)
const f = Object.freeze([1, 2, 3])
try { f.unshift(0) } catch (e) { console.log('frozenUnshift', e instanceof TypeError) }
try { f.splice(0, 1) } catch (e) { console.log('frozenSplice', e instanceof TypeError) }
show('frozenKept', f)
