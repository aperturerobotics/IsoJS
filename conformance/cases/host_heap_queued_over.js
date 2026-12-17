// host: fixture
// limits: heap=200000
// A string made in one native call takes the heap past its limit with no safe
// point after it: the run ends where it hands its queued host call over.
const big = 'x'.repeat(300000);
const p = host.later(new Uint8Array([1]));
console.log('queued', big.length);
await p;
console.log('unreached');
