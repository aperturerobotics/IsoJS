const inner = { valueOf() { return Math.min.apply(null, [7, 3, 9]) + Math.max.apply(null, [1, 2]) } }
console.log('nested', Math.max.apply(null, [1, inner, 4]))
const deep = (n) => n === 0 ? 0 : Math.max.apply(null, [n, { valueOf() { return deep(n - 1) } }])
console.log('deep', deep(30))
try {
  Math.max.apply(null, [1, { valueOf() { throw new Error('boom') } }, 3])
} catch (e) {
  console.log('caught', e.message)
}
console.log('after', Math.min.apply(null, [5, 4, 6]))
console.log('chars', String.fromCharCode.apply(null, [104, 105, 33]))
const big = []
for (let i = 0; i < 5000; i++) big.push(i % 97)
console.log('bigmax', Math.max.apply(null, big), 'bigmin', Math.min.apply(null, big))
const arr = [0]
Array.prototype.push.apply(arr, [1, 2, 3])
console.log('push', arr.join(','))
const getters = { length: 3, get 0() { return Math.max.apply(null, [8, 2]) }, 1: 5, get 2() { return 1 } }
console.log('getters', Math.min.apply(null, getters))
console.log('closure', ((...r) => r.join('|')).apply(null, [1, , 3]))
const kept = function () { return arguments }.apply(null, [4, 5])
Math.max.apply(null, [100, 200])
console.log('kept', kept[0], kept[1], kept.length)
const b = Math.max.bind(null, 50)
console.log('bound', b.apply(null, [20, 60]))
