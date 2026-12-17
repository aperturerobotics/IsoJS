// A rejection whose handler is a native function or another promise's
// resolving function passes the reason on unchanged.
const inner = new Promise((res, rej) => Promise.reject(new Error("boom")).then(null, rej));
try { await inner; } catch (e) { console.log("caught", e.message, e instanceof Error); }
const outer = new Promise((res) => Promise.reject(7).then(null, res));
console.log("resolved with", await outer);
await Promise.reject("logged").then(null, console.log);
const r = await Promise.reject(new TypeError("t")).catch(String);
console.log(r);
