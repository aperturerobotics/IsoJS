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
  `respond`, `thenable`, `takes`, `tag`, `laterTag`), which cover values
  crossing to the host and back, what a host function throws, the bytes a
  call lends, asynchronous calls, a streaming `Response` whose body arrives
  in chunks, sync-thenable results, functions passed back to the host, and a
  tag's raw strings.
  `psychoscript/src/host_fixture.rs` and `host-fixture.go` must give the same
  values. The `host_*` cases use it.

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

Line coverage is the stronger check: build the reference runner with
`RUSTFLAGS='-C instrument-coverage'`, run it over every case and bench, merge
the profiles with `llvm-profdata merge`, and list the crate's lines that
`llvm-cov export` reports as never run. `option_name_paths`,
`name_tables_by_entry` and `captured_pattern_params` came from that list. The
`date_clock_*` cases cover the clock and zone paths, including the zone names
psychoscript gives UTC and GMT. The `modules_fs_*` cases cover the
`fs/promises` alias.

Programs can't reach these lines, so the suite leaves them out:

- Namespaces. IsoJS's live VM has no namespace globals yet. The
  `host_response_*` cases cover `Response` and its body stream.
- `snapshot.rs`, the snapshot builder's native and shape tables. A host uses
  them to suspend and restore a run, and no program can observe them.
- The `InvalidData` arm of `helper_throw`. No caller reaches it.
