# Conformance

IsoJS ports psychoscript, so psychoscript's Rust crate is the reference: every
case's IsoJS output must match the output recorded from psychoscript. Where
psychoscript departs from other engines (strict mode everywhere, no cyclic
objects, no private fields or `new.target`), IsoJS follows psychoscript.

## Layout

- `cases/<name>.js`: one behavior per case, so a known-broken marker hides only
  its own bug.
- `bench/<name>.js`: larger workloads that are also checked for output and
  timed.
- `<name>.out`: psychoscript's recorded output for the case.
- `psychoscript/`: the reference runner, a small Rust binary over the pinned
  `psychoscript` crate.
- `goja/`: a second timing reference on goja, the established pure Go engine.
  It is its own module so IsoJS never depends on goja, and its output is never
  the oracle.

A case is a program body: it may `await` and `return` at top level, and its
return value crosses as JSON. Its output is the program's log lines, then
`=> <json>` for a non-null result, then `!! <kind>` if it fails. The kind is the
thrown error's name, `value` for a thrown non-error, `syntax`, `timeout`,
`crash` (IsoJS died without a report), or a psychoscript diagnostic kind such as
`InvalidDataValue`.

A `syntax` failure also carries `L:C message`: the parse error's line, column
and full message with its source frame, or for syntax that compiles but is
refused when it runs (`with`, `debugger`, `import.meta`, class static blocks,
private members), the first frame of the thrown error's stack and its stack.
The `syntax_*` cases pin psychoscript's wording and positions for each parse
error, so a message that drifts from oxc's fails the suite.

## Known-broken cases

A case IsoJS fails carries a header line:

```js
// known-broken: Array.prototype.splice missing
```

A known-broken case that fails is reported as `known-broken` and skipped. A
known-broken case that passes fails the suite, so the marker is removed in the
same change as the fix.

## Completeness

The suite should reach every behavior psychoscript's pinned crate defines. To
check it, list every quoted identifier in the crate's `src/builtins`, `host.rs`,
`streaming.rs`, `runtime.rs`, `promise.rs`, `iteration.rs`, `classes.rs` and
`object.rs`, and print the ones no case or bench file contains:

```sh
P=~/.cargo/registry/src/index.crates.io-*/psychoscript-0.9.0/src
rg -o --no-filename '"([A-Za-z_$][A-Za-z0-9_$]{2,})"' -r '$1' $P/builtins \
  $P/host.rs $P/streaming.rs $P/runtime.rs $P/promise.rs $P/iteration.rs \
  $P/classes.rs $P/object.rs | sort -u > /tmp/psy-words.txt
cat conformance/cases/*.js conformance/bench/*.js > /tmp/all-cases.js
while read n; do rg -q -F "$n" /tmp/all-cases.js || echo "$n"; done < /tmp/psy-words.txt
```

A name in a fixed table that decides behavior entry by entry needs every
entry spelled out in a case: `number_units_all` and `import_core_modules` hold
the sanctioned units and Node core modules, and `builtin_name_tables` the
Date.parse words, calendar and collation ids, Buffer codes and argument names,
regexp escapes and flag order, tags, UTF-8 labels and rounding priorities.
`internal_native_names` checks where the internal natives' names could
leak: function names and source text, stacks and unbound identifiers.

With psychoscript 0.9.0 the check lists 858 names, and these 33 remain, each
checked against the crate's source:

- Output values the `.out` files hold: `Null`, `Undefined`, `Arguments`,
  `Crypto` and the codes `ERR_BUFFER_OUT_OF_BOUNDS`, `ERR_INVALID_ARG_TYPE`,
  `ERR_INVALID_BUFFER_SIZE`, `ERR_OUT_OF_RANGE` and `ERR_UNKNOWN_ENCODING`.
- `Array$fromAsync`, the prelude's internal atom: `internal_native_names`
  shows `Array.fromAsync` named `fromAsync` and no frame of it in stacks.
- `Response` members `arrayBuffer`, `bodyUsed`, `cancel`, `formData`, `mode`,
  `pipeThrough`, `pipeTo`, `redirected`, `releaseLock`, `statusText` and
  `tee`: a `Response` exists only when a host function returns
  `HostValue::Response` (`host.rs` `response_from_host`), and the runner's
  `Runtime::make()` registers no host functions.
- Test fixtures inside `#[cfg(test)]` modules: `_MUTATED`, `builder_lower`,
  `BUILDER_UPPER`, `hello_world_123` and `HELLO_WORLD_123` (`builtins/string.rs`)
  and `world` (`builtins/array.rs`).
- Rust only text: `compiler` and `wasm32` in `cfg` attributes, `Run` and
  `metadata` in `Run`'s `Debug` impl, and `Derivations` and `groupKey` in doc
  comments.

## Running

```sh
# Record psychoscript's output after adding or editing a case.
cd conformance/psychoscript && cargo build --release && cd ../..
conformance/psychoscript/target/release/psychoscript-conformance --record \
  conformance/cases/*.js conformance/bench/*.js > /dev/null

# Check IsoJS against the recordings.
go test -run TestConformance ./conformance
go run ./cmd/isojs-conformance

# Compare benchmark timings (median of 5 fresh runs each).
conformance/psychoscript/target/release/psychoscript-conformance --repeat 5 \
  conformance/bench/*.js > psy.jsonl
(cd conformance/goja && go build -o ../../goja-conformance .)
./goja-conformance -repeat 5 conformance/bench/*.js > goja.jsonl
go run ./cmd/isojs-conformance -repeat 5 -reference psychoscript=psy.jsonl \
  -reference goja=goja.jsonl conformance/bench
```

Each `-reference name=path` adds a column of that engine's median and IsoJS's
ratio to it; a bare path names psychoscript.

Each IsoJS case runs in a child process, so a panic or Go stack overflow fails
one case instead of the suite. The `Conformance` workflow re-records every case,
fails if a recording changed, runs the suite, and writes the verdicts and the
timing table to the job summary.
