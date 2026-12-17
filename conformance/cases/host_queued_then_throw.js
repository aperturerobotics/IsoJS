// host: fixture
// A host call queued before an uncaught error ends the run.
const p = host.later(new Uint8Array([1]));
console.log("queued");
throw new Error("stop");
