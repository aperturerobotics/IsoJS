<div align="center">
  <h1>IsoJS</h1>

  <h3>Confined, resumable JavaScript isolates in pure Go</h3>

  <p>
    Run untrusted JavaScript in isolated, serializable VM instances with zero ambient access.
  </p>

  <p>
    <a href="https://pkg.go.dev/github.com/aperturerobotics/isojs"><img src="https://pkg.go.dev/badge/github.com/aperturerobotics/isojs.svg" alt="Go Reference" /></a>
    <a href="https://deepwiki.com/aperturerobotics/IsoJS"><img src="https://img.shields.io/badge/DeepWiki-aperturerobotics%2FIsoJS-blue.svg?logo=data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAACwAAAAyCAYAAAAnWDnqAAAAAXNSR0IArs4c6QAAA05JREFUaEPtmUtyEzEQhtWTQyQLHNak2AB7ZnyXZMEjXMGeK/AIi+QuHrMnbChYY7MIh8g01fJoopFb0uhhEqqcbWTp06/uv1saEDv4O3n3dV60RfP947Mm9/SQc0ICFQgzfc4CYZoTPAswgSJCCUJUnAAoRHOAUOcATwbmVLWdGoH//PB8mnKqScAhsD0kYP3j/Yt5LPQe2KvcXmGvRHcDnpxfL2zOYJ1mFwrryWTz0advv1Ut4CJgf5uhDuDj5eUcAUoahrdY/56ebRWeraTjMt/00Sh3UDtjgHtQNHwcRGOC98BJEAEymycmYcWwOprTgcB6VZ5JK5TAJ+fXGLBm3FDAmn6oPPjR4rKCAoJCal2eAiQp2x0vxTPB3ALO2CRkwmDy5WohzBDwSEFKRwPbknEggCPB/imwrycgxX2NzoMCHhPkDwqYMr9tRcP5qNrMZHkVnOjRMWwLCcr8ohBVb1OMjxLwGCvjTikrsBOiA6fNyCrm8V1rP93iVPpwaE+gO0SsWmPiXB+jikdf6SizrT5qKasx5j8ABbHpFTx+vFXp9EnYQmLx02h1QTTrl6eDqxLnGjporxl3NL3agEvXdT0WmEost648sQOYAeJS9Q7bfUVoMGnjo4AZdUMQku50McDcMWcBPvr0SzbTAFDfvJqwLzgxwATnCgnp4wDl6Aa+Ax283gghmj+vj7feE2KBBRMW3FzOpLOADl0Isb5587h/U4gGvkt5v60Z1VLG8BhYjbzRwyQZemwAd6cCR5/XFWLYZRIMpX39AR0tjaGGiGzLVyhse5C9RKC6ai42ppWPKiBagOvaYk8lO7DajerabOZP46Lby5wKjw1HCRx7p9sVMOWGzb/vA1hwiWc6jm3MvQDTogQkiqIhJV0nBQBTU+3okKCFDy9WwferkHjtxib7t3xIUQtHxnIwtx4mpg26/HfwVNVDb4oI9RHmx5WGelRVlrtiw43zboCLaxv46AZeB3IlTkwouebTr1y2NjSpHz68WNFjHvupy3q8TFn3Hos2IAk4Ju5dCo8B3wP7VPr/FGaKiG+T+v+TQqIrOqMTL1VdWV1DdmcbO8KXBz6esmYWYKPwDL5b5FA1a0hwapHiom0r/cKaoqr+27/XcrS5UwSMbQAAAABJRU5ErkJggg==" alt="DeepWiki" /></a>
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

## Getting Started

Add IsoJS to your Go module:

```sh
go get github.com/aperturerobotics/isojs
```

Run JavaScript in a persistent isolated session:

```go
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/aperturerobotics/isojs"
)

func main() {
	session := isojs.NewREPLSession(os.Stdout)

	if _, err := session.Eval(`const fib = (n) => (n <= 1 ? n : fib(n - 1) + fib(n - 2));`); err != nil {
		log.Fatal(err)
	}

	val, err := session.Eval(`fib(10)`)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(session.Format(val)) // 55
}
```

Or launch the interactive REPL / CLI directly:

```sh
go run github.com/aperturerobotics/isojs/cmd/isojs@latest
go run github.com/aperturerobotics/isojs/cmd/isojs@latest -e 'console.log([1, 2, 3].map(x => x * 2))'
```

## Status

IsoJS is in active development. The Go module
(`github.com/aperturerobotics/isojs`) includes a working pure-Go strict-mode
JavaScript compiler, bytecode VM, built-in standard library, host capability
boundary, snapshot codec, and interactive REPL (`cmd/isojs`). APIs may still
evolve before `v1.0.0`.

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

A session created with `DefineGlobalThis` runs standard JavaScript bundles. It
adds `globalThis`, `Proxy`, `Reflect`, callable `Symbol`, private class
members, class static blocks, `new.target`, wrapper objects such as
`new String('a')`, and `Array.prototype` methods that take array-likes.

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
