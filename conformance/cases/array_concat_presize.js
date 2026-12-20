// concat flattens Array arguments one level, keeps holes, keeps non
// arrays and array likes whole, reads a self argument as it was before
// the call, and refuses a result past the maximum array length.
const sparse = [0, , 2]
sparse.length = 5
const a = [1, 2]
const out = []
out.push(a.concat(a, [a], 3, 'x', { length: 2, 0: 'y' }, sparse, [], [[4]]).map(String))
out.push([].concat().length, [].concat([], []).length, [, 'h'].concat([, ]).map(String))
const big = []
for (let i = 0; i < 300; i++) big.push(i)
const joined = big.concat(big, 'end', big)
out.push(joined.length, joined[299], joined[300], joined[600], joined[601], joined[900])
out.push(sparse.concat(1).map(String))
let err
try { const h = []; h.length = 4294967295; [1].concat(h) } catch (e) { err = e.name }
out.push(err)
return out
