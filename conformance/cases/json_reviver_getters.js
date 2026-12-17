var log = [];
try {
  JSON.parse('{"a":1,"b":2,"c":3}', function (k, v) { log.push(k + "=" + String(v)); if (k === "a") Object.defineProperty(this, "b", { get() { log.push("get"); return 42; }, enumerable: true, configurable: true }); return v; });
} catch (e) { log.push(e.message); }
console.log(log.join(" | "));
log = [];
try {
  JSON.parse('{"a":1,"b":{"x":1},"c":3}', function (k, v) { log.push(k + "=" + JSON.stringify(v)); if (k === "a") Object.defineProperty(this, "b", { get() { return {y: 2}; }, enumerable: true, configurable: true }); return v; });
} catch (e) { log.push(e.message); }
console.log(log.join(" | "));
log = [];
try {
  var r = JSON.parse('{"a":1,"b":2}', function (k, v) { log.push(k); if (k === "a") Object.defineProperty(this, "b", { get() { return 42; }, set(x) { log.push("set" + x); }, enumerable: true, configurable: true }); return v; });
  log.push(JSON.stringify(r));
} catch (e) { log.push(e.message); }
console.log(log.join(" | "));
