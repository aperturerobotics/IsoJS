const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const j = (x) => JSON.stringify(x)
const isArr = Array.isArray
console.log(isArr([]), isArr({}), Array.isArray.call(null, [1]), [[1], 2].map(Array.isArray).join())
// Sparse arrays and holes through each method.
const sp = [1, , 3]; sp[6] = 7
console.log(sp.length, j(sp.slice(1, 4)), sp.indexOf(undefined), sp.includes(undefined), sp.lastIndexOf(7), sp.lastIndexOf(1, 0), sp.lastIndexOf(3, -6), sp.lastIndexOf(3, -99), sp.indexOf(7, 99), sp.indexOf(1, -99), j(sp.at(1)), sp.at(-99))
console.log(sp.reduce((a, x, i) => a + x * i, 0), sp.reduceRight((a, x, i) => a + ':' + i, 's'), t(() => [, ,].reduce((a, x) => a)), [, 5].reduce((a, x) => a + x), j(sp.flat()), sp.join('-'), String(sp), j([...sp.keys()]))
const sp2 = [3, , 1, , 2]; sp2.sort(); console.log(j(sp2), sp2.length, 1 in sp2, 4 in sp2)
const sp3 = [, 'b', undefined, 'a']; sp3.reverse(); console.log(j(sp3), 0 in sp3, 3 in sp3)
const sp4 = [1, 2, , 4]; console.log(sp4.pop(), sp4.pop(), sp4.length, 2 in sp4, [].shift(), [, 1].shift())
const sp5 = [1, , 3]; sp5.fill(9, 1, 2); console.log(j(sp5), j([1, , 3].copyWithin(0, 1)), j([1, 2, 3, 4, 5].copyWithin(2, 0)), j([1, 2, 3].copyWithin(0, 5)), j([1, , 3].toReversed()))
// Searches with positions and non-finite numbers.
const a = [1, NaN, 3, 1, -0]
console.log(a.indexOf(1, 1), a.indexOf(NaN), a.includes(NaN), a.indexOf(0), a.lastIndexOf(0), a.lastIndexOf(1, 2), a.lastIndexOf(1, { valueOf() { return 10 } }), a.lastIndexOf(9), [].lastIndexOf(1), [].indexOf(1), a.indexOf(1, Infinity), a.lastIndexOf(1, -Infinity))
const objs = [{}, 'x', 1n, null], ob = objs[0]
console.log(objs.indexOf(ob), objs.lastIndexOf(ob), objs.indexOf('x'), objs.lastIndexOf('x'), objs.indexOf(1n), objs.lastIndexOf(1n), objs.indexOf(null), objs.lastIndexOf(null), objs.includes(1n), ['a', 'b', 'a'].lastIndexOf('a', 1))
// Frozen arrays refuse changes; pop and shift name the index.
const fz = Object.freeze([1, 2, 3])
console.log(t(() => fz.pop()), t(() => fz.shift()), t(() => fz.push(1)), t(() => fz.unshift(0)), t(() => fz.splice(0, 1)), t(() => fz.fill(0)), t(() => fz.copyWithin(0, 1)), t(() => fz.reverse()), t(() => fz.sort()), j(fz.toSorted((x, y) => y - x)))
// concat with array-likes, spreadables, nested objects and primitives.
const sprd = { length: 2, 0: 'p', 1: 'q', [Symbol.isConcatSpreadable]: true }
const nested = [{ k: 1 }]
console.log(j([1].concat(2, [3, [4]], sprd, 'st', nested, null)), [].concat().length, j([].concat([], [])), j([1, , 2].concat([, 3])), [1].concat(nested)[1] === nested[0])
// join and toString: nested arrays, cycles, separators and non-arrays.
const cyc = [1, 2]
console.log(t(() => cyc.push(cyc)), t(() => cyc.fill(cyc)), t(() => cyc.unshift(cyc)), t(() => { cyc[0] = cyc }), cyc.length)
console.log([].join(), [1, [2, [3, null]], undefined].join(';'), [1, 2].join(undefined), [1, 2].join({ toString() { return '+' } }), [1n, 'a', true].join(''), [[]].join(), t(() => Array.prototype.join.call({ length: 2, 0: 'a', 1: 'b' })))
console.log(Array.prototype.toString.call({}), Array.prototype.toString.call({ join() { return 'J' } }), t(() => Array.prototype.toString.call(null)), Array.prototype.toString.call(5), [1, [2, 3]].toString(), [Symbol.iterator].length)
// sort default with mixed kinds and undefined.
console.log([10n, 9, '8', undefined, true, null, 1n, -1].sort().join('|'), j([3, undefined, , 1].sort()), j(['b', undefined, 'a'].sort()), [2n, 10n, 1n].sort().join('|'))
// flat and flatMap depths, splice argument counts, slice bounds.
console.log(j([1, [2, [3, [4]]]].flat({ valueOf() { return 2 } })), j([1, [2, [3]]].flat(Infinity)), j([1, [2]].flat(0)), j([1, [2]].flat(-1)), j([[1], , [2]].flatMap((x) => x)), j([1, 2].flatMap((x) => [x, [x]])))
const sl = [1, 2, 3, 4]
console.log(j(sl.slice(3, 1)), j(sl.slice(-2)), j([1, 2, 3].splice()), j([1, 2, 3].splice(1)), j([1, 2, 3].toSpliced()), j([1, 2, 3].toSpliced(1)), j([1, 2, 3].with(-1, 9)), t(() => [1].with(5, 0)))
// push and unshift many, then into a sparse tail.
const p = [1]; p.push(2, 3, 4); p.unshift(-1, 0); const ps = []; ps[3] = 'x'; ps.push('y'); console.log(j(p), j(ps), ps.length)
// Array.from with a string, an iterator, an array-like and a map function.
console.log(j(Array.from('a😀')), j(Array.from(new Set([1, 1, 2]))), j(Array.from({ length: 2 }, (_, i) => i * 2)), j(Array.from([1, , 3])), t(() => Array.from({ [Symbol.iterator]: 1 })))
// Positions read as optNumber: an object converts without its own methods,
// so only an array or a Date is a number.
const vo = { valueOf() { return 1 } }, one = [1], when = new Date(1)
console.log([1, 2, 1].indexOf(1, vo), [1, 2, 1].lastIndexOf(1, vo), [1, 2].includes(1, vo), [1, 2].at(vo), [1, 2].at(one), j([1, 2, 3].slice(vo, one)), j([1, 2, 3].splice(vo, one)), j([1, 2, 3].toSpliced(one, vo)), j([1, 2, 3].fill(0, vo, when)), j([1, 2].with(vo, 9)), j([[1, [2]]].flat(one)), j([1, 2, 3].slice([2])))
