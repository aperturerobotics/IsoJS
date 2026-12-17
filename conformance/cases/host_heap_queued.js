// host: fixture
// limits: heap=2000000
// Asynchronous host calls queued under a heap limit: the run measures the
// heap where it hands the queued calls to the host, and again when nothing
// is left to run but the calls it queued.
const keep = [];
for (let i = 0; i < 2000; i++) keep.push({ i });
const a = host.later(new Uint8Array([1]));
const b = host.later(new Uint8Array([2]));
const [x, y] = await Promise.all([a, b]);
console.log([...x[0]], [...y[0]], keep.length);
return keep.length;
