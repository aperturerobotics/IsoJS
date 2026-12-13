<div align="center">
  <h1>IsoJS</h1>

  <h3>Confined, resumable JavaScript isolates in pure Go</h3>

  <p>
    Run untrusted JavaScript in isolated, serializable VM instances with zero ambient access.
  </p>
</div>

--------

**IsoJS** is a confined, resumable JavaScript runtime written in pure Go.
Named after the ISOs (Isomorphic Algorithms) from *Tron*, and for isolating
JavaScript instances, IsoJS compiles modern strict-mode JavaScript to bytecode
and executes it inside a self-contained virtual machine with no ambient access
to the filesystem, network, process environment, or timers.

The only way a program reaches the outside world is through the explicit host
functions and namespaces you provide. A running isolate can be suspended while
waiting on host work, serialized to bytes, and resumed later in the same
process or on another machine with the same result.

Use IsoJS to run code you do not fully trust (from a model, a user, or a
plugin) against a capability-bounded API you control, and to keep stateful
programs alive across process restarts and migrations.

Features:

- **Isolated by Default**: No ambient filesystem, network, process, timers, `eval`, or prototype mutation
- **Suspend & Resume**: Pause an isolate mid-execution, serialize its VM state to bytes, and resume it elsewhere
- **Persistent Sessions**: Keep top-level bindings alive across sequential or cooperatively concurrent evaluations
- **Explicit Host Capabilities**: Expose sync, async, idempotent, durable, and lazy-namespace host functions across a copied boundary
- **Deterministic & Bounded**: Enforce wall-time, step, heap, and output budgets without OS-level sandboxing for pure compute
- **Pure Go Embedding**: Embed directly into Go services, CLIs, and local-first apps with zero CGo or external runtime processes

## Status

IsoJS is in active early development (initial bootstrap). The Go module
(`github.com/aperturerobotics/isojs`) is being built from first principles as a
pure-Go confined JavaScript runtime.

## Architecture

IsoJS separates compilation, execution, host capabilities, and state
serialization into small, composable Go packages:

- **Compiler & Bytecode**: Parses strict-mode ES modules/scripts into an AST and
  lowers them into a compact, deterministic bytecode representation.
- **Isolate VM**: Executes bytecode inside an isolated heap and microtask
  scheduler with hard step, memory, depth, and timeout bounds.
- **Host Boundary**: Marshals values across the host/guest boundary by copy,
  supports `sync`, `async`, idempotent, and durable host calls, and exposes
  lazy namespaces for large capability catalogs.
- **Snapshots**: Encodes suspended runs and persistent sessions into a
  build-pinned binary format that validates on resume and supports lazy
  unloading of cold bindings.

## Security Model

- **No ambient I/O**: No `fetch`, `fs`, `process`, timers, or host globals;
  everything outside the isolate is a host function you explicitly register.
- **No dynamic code**: No `eval`, `Function` constructor, or `with`; all
  programs execute in strict mode only.
- **No prototype mutation**: No `Object.setPrototypeOf`, `__proto__`
  assignment, legacy accessors, `Proxy`, or `Reflect`, preventing guest code
  from tampering with built-ins.
- **Bounded execution**: Enforced limits on active time, steps, memory, value
  nesting depth, output size, and pending promises.
- **Checked snapshots**: Snapshots record a build digest of the bytecode
  format, opcodes, codecs, and built-ins, rejecting mismatched or malformed
  bytes on resume.

## Language Scope

IsoJS targets modern strict-mode JavaScript: `let`/`const`, destructuring,
spread, arrow/async/generator functions (including async generators and
`for await`), classes, getters/setters, `try`/`finally`, top-level `await` and
`return`, and host-bound `import`/`require`, along with standard pure-data
built-ins (`Object`, `Array`, `String`, `Number`, `BigInt`, `Math`, `JSON`,
`Date`, `RegExp`, `Map`, `Set`, `Promise`, `Iterator` helpers, errors, `URL`,
`URLSearchParams`, `Headers`, `TextEncoder`/`TextDecoder`, `ArrayBuffer`,
`DataView`, `Uint8Array`, `structuredClone`, and `console`).

Features excluded by design include sloppy mode, `eval`/`new Function`, `with`,
prototype mutation, `Proxy`/`Reflect`, arbitrary `Symbol()`, weak references,
ambient runtime I/O, and background timers.

## Attribution & Inspiration

IsoJS can be considered a Go port of [Psychoscript] (Rust). It is inspired by
and grateful to the following projects and their authors:

- **[Psychoscript]** by Anomaly (MIT License): the original Rust confined,
  resumable JavaScript runtime whose architecture, host capability model,
  bytecode VM design, and snapshot semantics IsoJS ports to pure Go.
- **[QuickJS]** by Fabrice Bellard and Charlie Gordon (MIT License):
  inspiration for compact, embeddable, standards-compliant JavaScript VM design
  and bytecode execution.
- **[Goja]** by Dmitry Panov (MIT License): inspiration for idiomatic,
  pure-Go ECMAScript engine architecture and Go/JS host interoperability.

[Psychoscript]: https://github.com/anomalyco/psychoscript
[QuickJS]: https://bellard.org/quickjs/
[Goja]: https://github.com/dop251/goja

## License

See [LICENSE](./LICENSE) for copyright and licensing terms.

## Support and Community

IsoJS is developed by [Aperture Robotics] as part of the [Spacewave] ecosystem.

Please open a [GitHub issue] with any questions, issues, or suggestions, or
reach out via [Email] or [Discord].

[Aperture Robotics]: https://aperture.us
[Spacewave]: https://spacewave.app
[GitHub issue]: https://github.com/aperturerobotics/IsoJS/issues/new
[Email]: mailto:oss@spacewave.app
[Discord]: https://discord.gg/KJutMESRsT
