// The built-in toJSON of Date and URL inside arrays gets the index as its key,
// and an error whose message is undefined or deleted writes an empty message.
console.log(JSON.stringify([new Date(0), new URL('http://a/b')]));
console.log(JSON.stringify([[new Date(1)]], null, 1));
const e = new Error('x'); e.message = undefined; console.log(String(e), JSON.stringify(e));
const f = new RangeError('y'); delete f.message; console.log(String(f), JSON.stringify([f]));
const g = new Error('z'); g.name = undefined; g.message = undefined; console.log(String(g), JSON.stringify({g}));
