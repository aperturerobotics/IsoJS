const xs = [0, -0, 1, 7, 255, 4294967295, 4294967296, 2 ** 53 - 1, 2 ** 53, 2 ** 60, -1, -255, 0.5, -0.5, 255.75, 1e21, NaN, Infinity, -Infinity, 1 / 3]
for (const x of xs) console.log(String(x), x.toString(2), x.toString(16), x.toString(36))
const radices = [16, 16.9, 4294967312, -4294967280, NaN, 0, 37 - 4294967296, 2 ** 32 + 2]
for (const r of radices) console.log('parseInt', String(r), parseInt('ff', r), parseInt('101', r))
console.log('neg', parseInt('z', -4294967260))
let n = 0
for (let i = 0; i < 2000; i++) n += i.toString(16).length + (i * 7).toString(2).length + parseInt(i.toString(36), 36)
console.log('loop', n)
const bigs = [2 ** 53 + 2, 2 ** 60 + 1024, 2 ** 64, 1e21, 123456789012345680000, 1.7976931348623157e308, -(2 ** 70), 2 ** 53 * 3]
for (const x of bigs) console.log('big', x.toString(3), x.toString(7), x.toString(36), x.toString(2).length, x.toString(32))
