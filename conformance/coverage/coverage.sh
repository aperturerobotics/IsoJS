#!/bin/bash
# coverage.sh: measure which lines of the pinned psychoscript crate the
# conformance cases and benches run, then classify the lines they miss.
#
# Run from the repository root. Builds the reference runner with LLVM
# coverage instrumentation into .tmp/psy-cov, runs every case and bench,
# merges the profiles and writes .tmp/psy.lcov, then runs ledger.py, which
# writes conformance/coverage/ledger.txt using the reviewed reasons in
# conformance/coverage/reasons.txt. Needs the llvm-tools rustup
# component for the pinned toolchain.
set -euo pipefail
OUT=$PWD/.tmp
mkdir -p "$OUT"
( cd conformance/psychoscript &&
  rustup component add llvm-tools >/dev/null 2>&1 || true
  CARGO_TARGET_DIR=$OUT/psy-cov RUSTFLAGS='-C instrument-coverage' \
    LLVM_PROFILE_FILE=$OUT/psy-build/%p-%m.profraw cargo build --release --locked -q )
SYSROOT=$(cd conformance/psychoscript && rustc --print sysroot)
BIN=$(dirname "$(find "$SYSROOT/lib/rustlib" -name llvm-profdata -type f | head -1)")
RUNNER=$OUT/psy-cov/release/psychoscript-conformance
rm -rf "$OUT/psy-prof"
mkdir -p "$OUT/psy-prof"
ls conformance/cases/*.js conformance/bench/*.js |
  LLVM_PROFILE_FILE=$OUT/psy-prof/%p-%m.profraw xargs -P 4 -n 20 "$RUNNER" > "$OUT/psy-cov-run.log" 2>&1 || true
"$BIN/llvm-profdata" merge -sparse "$OUT"/psy-prof/*.profraw -o "$OUT/psy.profdata"
"$BIN/llvm-cov" export --format=lcov --instr-profile="$OUT/psy.profdata" "$RUNNER" > "$OUT/psy.lcov" 2>/dev/null
python3 conformance/coverage/ledger.py "$OUT/psy.lcov" conformance/coverage/reasons.txt > conformance/coverage/ledger.txt
tail -n 30 conformance/coverage/ledger.txt
