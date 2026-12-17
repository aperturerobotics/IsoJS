// host: fixture
// limits: steps=5000
// A host call queued before the run passes its step limit is never started:
// the run ends with the limit's error.
const p = host.later(new Uint8Array([1]));
console.log("queued");
let i = 0;
while (true) i++;
