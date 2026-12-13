function* g() { yield 1; yield Promise.resolve(2) }
const a = await Promise.all(g())
const b = await Promise.allSettled(new Set([3]))
let c; try { await Promise.all(7) } catch (e) { c = e.message }
const arr = [1, 2]; arr[Symbol.iterator] = function* () { yield 9 }
let d; try { await Promise.race({ [Symbol.iterator]() { return { next() { throw new RangeError("boom") } } } }) } catch (e) { d = e.name + ":" + e.message }
let e2; try { await Promise.any({ [Symbol.iterator]: null }) } catch (e) { e2 = e.message }
return [a, b, c, Array.from(arr), [...arr], Array.from([1, , 3]), d, e2]
