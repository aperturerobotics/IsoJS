// Every Node core module name psychoscript fixes, required bare, with node:
// and with a subpath, then names outside the list: a module the run provides
// resolves to its keys, and any other is refused with the message for a
// runtime module or for a package.
const names = ["assert", "async_hooks", "buffer", "child_process", "cluster", "console", "constants", "crypto", "dgram", "diagnostics_channel", "dns", "domain", "events", "fs", "http", "http2", "https", "inspector", "module", "net", "os", "path", "perf_hooks", "process", "punycode", "querystring", "readline", "repl", "stream", "string_decoder", "sys", "timers", "tls", "trace_events", "tty", "url", "util", "v8", "vm", "wasi", "worker_threads", "zlib"];
const load = (s) => {
  try { const m = require(s); return m && typeof m === "object" ? Object.keys(m).sort().join(",") : typeof m; } catch (e) { return e.name + ": " + e.message; }
};
for (const n of names) console.log(n, JSON.stringify([load(n), load("node:" + n), load(n + "/sub")]));
for (const n of ["bun:sqlite", "std:fs", "std:", "Assert", "zlibx", "events2", "@scope/pkg"]) console.log(n, JSON.stringify(load(n)));
