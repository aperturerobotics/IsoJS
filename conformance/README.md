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

A case may set up its run with leading comment lines, read by both runners:

- `// clock: now=<ms|error> zones=<name>:<minutes>,...` pins the run's clock.
  `Date.now()` returns `now`, or throws "clock unavailable" for `error`. Zone
  `i` (a name and its UTC offset in minutes) applies on the `i`th UTC day from
  2000-01-01, and zone 0 applies on every other day.
- `// global <name> = <json>` defines a host global holding plain data. Object
  keys must be sorted, since IsoJS defines them in sorted order.
- `// host: fixture` defines the `host` global: the host fixture's functions
  (`echo`, `show`, `value`, `fail`, `bump`, `later`, `laterFail`, `pending`,
  `respond`, `thenable`, `takes`, `tag`, `laterTag`, `durable`) and the
  `ns` namespace, which cover values crossing to the host and back, what a
  host function throws, the bytes a call lends, asynchronous calls, a
  streaming `Response` whose body arrives in chunks, sync-thenable results,
  functions passed back to the host, a tag's raw strings, namespace paths,
  and durable functions run without a suspend.
  `psychoscript/src/host_fixture.rs` and `host-fixture.go` must give the same
  values. The `host_*` cases use it.
- `// limits: steps=<n> slice=<ms> heap=<bytes> objects=<n> strings=<n>
  array=<n>` sets the run's step cap, time slice between awaits, heap cap,
  live object and string caps and largest array length, each optional, over
  the 5 s timeout. A run past one fails with `StepExceeded`,
  `SliceExceeded`, `MemoryLimitExceeded`, `ObjectLimitExceeded` or
  `StringLimitExceeded`; an array past its length throws a `RangeError`.
  The `lim_*` cases use it.
- `// lang: typescript` compiles the case as TypeScript, which erases type
  syntax. The `ts_*` cases use it; `ts_js` checks that plain JavaScript
  rejects a type annotation.

Both runners count each run's timeout in thread CPU time, so a loaded machine
does not time a case out.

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
P=$(echo ~/.cargo/registry/src/index.crates.io-*/psychoscript-0.9.0/src)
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
leak (function names and source text, stacks, unbound identifiers), each Buffer
error code and tag the output only shows, and each `Response` member, which a
case without a host reaches only as an unknown identifier: a `Response` exists
only when a host function returns `HostValue::Response`. `string_builder_aliases`
runs the JS programs from the crate's own string and array tests.
`rust_only_names` probes the names the crate quotes only in Rust (`cfg`
attributes, `Run`'s `Debug` impl, doc comments) as identifiers, as properties
of each builtin, in error text and stacks, and as `groupBy` keys.

With psychoscript 0.9.0 the check lists 858 names and prints none. The check
only shows each name appears in some case; for the tables above, the named
cases also record the behavior of every entry.

Line coverage is the stronger check. `conformance/coverage/coverage.sh`
builds the reference runner with LLVM coverage instrumentation, runs it over
every case and bench, merges the profiles and exports `.tmp/psy.lcov`. Then
`conformance/coverage/ledger.py` writes `conformance/coverage/ledger.txt`,
which lists every crate line no case runs under one class. A probe program
is kept as a case only when it runs lines no case ran before, and only after
IsoJS matches it. `option_name_paths`, `name_tables_by_entry`,
`captured_pattern_params`, `conversion_paths`, `member_target_order`,
`const_fold_paths`, `await_top_level_names`, `iterator_method_getters`,
`conversion_getters`, the `cov_*`, `iter_proto_*`, `json_parse_*`,
`syntax_regex_*`, `syntax_await_binding_*`, `syntax_await_lex_*` and
`syntax_await_hash_*` cases came from that list. Two of those probes found
divergences that are now fixed: the 16 MiB string limit and the U+FFFD
encoding of lone surrogates in `TextEncoder`. The `date_clock_*` cases cover
the clock and zone paths, including the zone names psychoscript gives UTC
and GMT. The `modules_fs_*` cases cover the `fs/promises` alias.

At isojs `3b8dcde` and the cases added with it, the cases leave 14493 of
psychoscript 0.9.0's 60895 lines unrun, down from 21619 when the line check
was first run. 11009 of those are in files that serve the host API rather than programs, and a
program cannot run them:

- `snapshot.rs`, `session.rs`, `live_session.rs`, `module_bytes.rs` and
  `program.rs`: suspending, restoring and serializing a run.
- `collector.rs`, `heap.rs`, `reach.rs`, `mem_stats.rs` and `cross.rs`:
  garbage collection, compaction and memory accounting. A program cannot
  observe when they run.
- `host.rs`, `host_function.rs`, `run.rs`, `runtime.rs`, `extension.rs`,
  `providers.rs`, `offload.rs` and `data.rs`: host calls, host data values
  and the embedding API, which the runner reaches only through `console` and
  its module resolver.

The other 3484 lines are in files programs do run (92% of those 44134 lines
ran). The ledger explains every one of them, so it prints `unexplained 0`:

- `dead:proven-callers` (1307 lines): functions whose every caller is in a
  host file or is itself proven unreachable.
- `branch:unreachable` (50): `unreachable!`, `debug_assert` and arms behind
  a receiver check the caller already made.
- `branch:host-token` (29): arms for `Value::Token` and namespaces, which
  only host values create.
- `gap:after-diverge` (72): a closing brace after a statement that never
  falls through, which no run can count.
- `reason:<tag>` (2026): lines `conformance/coverage/reasons.txt` explains,
  each with the source lines that prove it. The largest are `invariant`
  (989), arms an invariant of the reference's own data rules out, then the
  `promises_await` and locale provider options the runner leaves off, and
  the session and snapshot entry points a host calls.

A line moves out of the residual only by a case that runs it, after IsoJS
matches the case, or by a reason whose evidence names the source lines that
prove it. Probes for the last residual lines found divergences that are now
fixed: string `Symbol.iterator` methods in `Iterator.from`, the order of
`String.raw`'s reads and conversions, and the heap measure leaving out
values a built-in holds while it calls the program (the
`heap_limit_counts_*_held` cases).

A fast path is not assumed to match its slow path. The fused counting loop
`FOR_LOOP_INC` also runs when its counter or limit is an object, and the
probe that reached it (`for_loop_fused_convert`) found that IsoJS's fused
compares failed on an object whose `valueOf` returns a BigInt.

The ledger finds callers by name, not by type, so a dead function counts as
reachable when any function of the same name is called. Its classes
therefore err toward the residual. Rerun `coverage.sh` after a psychoscript
upgrade, and when IsoJS adds a fast path, and review the ledger's diff and
every `reasons.txt` entry against the new source.
