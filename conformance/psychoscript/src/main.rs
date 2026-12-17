//! Runs IsoJS conformance cases on psychoscript, the Rust reference IsoJS ports.
//!
//! Usage: `psychoscript-conformance [--record] [--repeat N] <case.js>...`
//!
//! For each case it prints one JSON line `{"name", "output", "ms"}` to stdout. `output` is the case's normalized
//! output (see `conformance/README.md`): its log lines, then `=> <json>` for a non-null result, then `!! <kind>` when
//! the run fails. `ms` holds `N` timings of compiling and running the case in a fresh run. With `--record` the output
//! is also written beside the case as `<case>.out`, the file the IsoJS side compares against.

mod host_fixture;

use std::{fs, path::Path, process::ExitCode, time::Instant};

use psychoscript::{Clock, ClockProvider, Diagnostic, DiagnosticKind, HostValue, Limits, Outcome, ProgramOptions, Runtime};

/// TIMEOUT_MS bounds one run of a case, in thread CPU time, so a loaded machine does not time a case out.
const TIMEOUT_MS: u64 = 5_000;

fn main() -> ExitCode {
    // Parse flags and the case paths.
    let mut record = false;
    let mut repeat = 1usize;
    let mut files = Vec::new();
    let mut args = std::env::args().skip(1);
    while let Some(arg) = args.next() {
        match arg.as_str() {
            "--record" => record = true,
            "--repeat" => repeat = args.next().and_then(|n| n.parse().ok()).unwrap_or(1).max(1),
            _ => files.push(arg),
        }
    }
    if files.is_empty() {
        eprintln!("usage: psychoscript-conformance [--record] [--repeat N] <case.js>...");
        return ExitCode::from(2);
    }

    // Run each case once for its output, then time it `repeat` times on fresh runs.
    let runtime = Runtime::make().limits(Limits { timeout_ms: Some(TIMEOUT_MS), clock: Clock::ThreadCpu, ..Default::default() });
    for file in &files {
        let source = match fs::read_to_string(file) {
            Ok(s) => s,
            Err(err) => {
                eprintln!("{file}: {err}");
                return ExitCode::FAILURE;
            }
        };
        // A case may ask for a fixture clock on its first line.
        let mut runtime = match FixtureClock::parse(&source) {
            Some(clock) => runtime.clone().clock(clock),
            None => runtime.clone(),
        };
        if let Some(limits) = fixture_limits(&source) {
            runtime = runtime.limits(limits);
        }
        let mut globals = fixture_globals(&source);
        if host_fixture::enabled(&source) {
            globals.push(("host".to_string(), host_fixture::global()));
        }
        if !globals.is_empty() {
            runtime = runtime.globals(move |_| globals.clone());
        }
        // A case leading with `// lang: typescript` compiles in erasable TypeScript mode.
        let options = ProgramOptions::new().typescript(typescript(&source));
        let output = normalize(&runtime.execute_with(source.as_str(), &options));
        let mut ms = Vec::with_capacity(repeat);
        for _ in 0..repeat {
            let start = Instant::now();
            let _ = runtime.execute_with(source.as_str(), &options);
            ms.push(start.elapsed().as_secs_f64() * 1e3);
        }
        if record {
            let out = Path::new(file).with_extension("out");
            if let Err(err) = fs::write(&out, &output) {
                eprintln!("{}: {err}", out.display());
                return ExitCode::FAILURE;
            }
        }
        let name = Path::new(file).file_stem().map(|s| s.to_string_lossy().into_owned()).unwrap_or_default();
        println!("{}", serde_json::json!({ "name": name, "output": output, "ms": ms }));
    }
    ExitCode::SUCCESS
}

/// fixture_limits gives the run limits a case asks for on one of its leading comment lines,
/// `// limits: steps=<n> slice=<ms> heap=<bytes> timeout=<ms> objects=<n> strings=<n> array=<n>`, over the runner's timeout and clock, or `None` when the case has no
/// such line or it is malformed. The IsoJS runner reads the same line (`conformance/limits.go`).
fn fixture_limits(source: &str) -> Option<Limits> {
    let line = source.lines().take_while(|line| line.starts_with("//")).find(|line| line.starts_with("// limits:"))?;
    let mut limits = Limits { timeout_ms: Some(TIMEOUT_MS), clock: Clock::ThreadCpu, ..Default::default() };
    for field in line["// limits:".len()..].split_whitespace() {
        let (key, value) = field.split_once('=')?;
        let n: u64 = value.parse().ok().filter(|&n| n > 0)?;
        match key {
            "steps" => limits.max_steps = Some(n),
            "slice" => limits.slice_ms = Some(n),
            "heap" => limits.max_heap_bytes = Some(n),
            "timeout" => limits.timeout_ms = Some(n),
            "objects" => limits.max_objects = Some(usize::try_from(n).ok()?),
            "strings" => limits.max_strings = Some(usize::try_from(n).ok()?),
            "array" => limits.max_array_length = Some(usize::try_from(n).ok()?),
            _ => return None,
        }
    }
    Some(limits)
}

/// typescript reports whether a case asks for erasable TypeScript mode on one of its leading comment lines.
fn typescript(source: &str) -> bool {
    source.lines().take_while(|line| line.starts_with("//")).any(|line| line.trim_end() == "// lang: typescript")
}

/// DAY_MS is one day in milliseconds.
const DAY_MS: f64 = 86_400_000.0;

/// ZONES_FROM_MS is 2000-01-01T00:00:00Z, the first day a fixture clock's zones cover.
const ZONES_FROM_MS: f64 = 946_684_800_000.0;

/// FixtureClock is the clock a case asks for on its first line, `// clock: now=<ms|error> zones=<name>:<minutes>,...`.
/// `now` is the time `Date` reads, or `error` for a clock that fails with the text `clock unavailable`. Zone `i` is the
/// local zone's designation and offset in minutes east of UTC on UTC day `i` from 2000-01-01; any other instant has the
/// first zone. The IsoJS runner reads the same line (`conformance/clock.go`).
struct FixtureClock {
    now: Option<f64>,
    zones: Vec<(String, f64)>,
}

impl FixtureClock {
    /// parse reads the clock line, or gives `None` when the case has none or it is malformed.
    fn parse(source: &str) -> Option<Self> {
        let rest = source.lines().next()?.strip_prefix("// clock:")?;
        let mut clock = FixtureClock { now: None, zones: Vec::new() };
        for field in rest.split_whitespace() {
            let (key, value) = field.split_once('=')?;
            match key {
                "now" if value == "error" => clock.now = None,
                "now" => clock.now = Some(value.parse().ok()?),
                "zones" => {
                    for zone in value.split(',') {
                        let (name, minutes) = zone.rsplit_once(':')?;
                        clock.zones.push((name.to_string(), minutes.parse::<f64>().ok()? * 60_000.0));
                    }
                }
                _ => return None,
            }
        }
        if clock.zones.is_empty() {
            return None;
        }
        Some(clock)
    }
}

impl ClockProvider for FixtureClock {
    fn now_ms(&self) -> Result<f64, String> {
        self.now.ok_or_else(|| "clock unavailable".to_string())
    }

    fn utc_offset_ms(&self, utc_ms: f64) -> (f64, String) {
        let day = ((utc_ms - ZONES_FROM_MS) / DAY_MS).floor();
        let i = if day >= 0.0 && day < self.zones.len() as f64 { day as usize } else { 0 };
        let (name, offset) = &self.zones[i];
        (*offset, name.clone())
    }
}

/// fixture_globals reads the case's leading `// global <name> = <json>` lines: host globals holding plain data, such as
/// an `fs` object for the `fs/promises` alias. Object keys must be sorted, as the IsoJS side defines them in sorted
/// order. The IsoJS runner reads the same lines (`conformance/globals.go`). A malformed line is skipped.
fn fixture_globals(source: &str) -> Vec<(String, HostValue)> {
    source
        .lines()
        .take_while(|line| line.starts_with("//"))
        .filter_map(|line| {
            let (name, text) = line.strip_prefix("// global ")?.split_once(" = ")?;
            let value: serde_json::Value = serde_json::from_str(text).ok()?;
            Some((name.trim().to_string(), host_value(&value)))
        })
        .collect()
}

/// host_value copies JSON into a host value.
fn host_value(value: &serde_json::Value) -> HostValue {
    match value {
        serde_json::Value::Null => HostValue::Null,
        serde_json::Value::Bool(b) => HostValue::Bool(*b),
        serde_json::Value::Number(n) => HostValue::Number(n.as_f64().unwrap_or(f64::NAN)),
        serde_json::Value::String(s) => HostValue::from(s.as_str()),
        serde_json::Value::Array(items) => HostValue::Array(items.iter().map(|v| Some(host_value(v))).collect()),
        serde_json::Value::Object(map) => {
            HostValue::Object(map.iter().map(|(k, v)| (k.as_str().into(), host_value(v))).collect())
        }
    }
}

/// normalize renders an outcome in the conformance output format.
fn normalize(outcome: &Outcome) -> String {
    let mut lines = outcome.log_lines();
    match outcome.json() {
        Ok(serde_json::Value::Null) => {}
        Ok(value) => lines.push(format!("=> {value}")),
        Err(diag) => lines.push(format!("!! {}", failure(&diag))),
    }
    let mut text = lines.join("\n");
    text.push('\n');
    text
}

/// failure names a failed run: the thrown error's name, `value` for a thrown non-error, or the limit or phase that
/// stopped it. A syntax failure also gives its location and message, the text a host shows the model.
fn failure(diag: &Diagnostic) -> String {
    match &diag.kind {
        DiagnosticKind::ParseError | DiagnosticKind::UnsupportedSyntax => {
            let at = diag.location.map(|(l, c)| format!("{l}:{c}")).unwrap_or_else(|| "-".into());
            format!("syntax {at} {}", diag.message_lossy().replace('\n', "\\n"))
        }
        DiagnosticKind::TimeoutExceeded => "timeout".into(),
        DiagnosticKind::ExecutionFailure => error_name(&diag.message_lossy()),
        other => format!("{other:?}"),
    }
}

/// error_name takes the error name from the first line of an uncaught-error message such as `TypeError: x`.
fn error_name(message: &str) -> String {
    let first = message.lines().next().unwrap_or_default();
    let head = first.split(':').next().unwrap_or_default();
    if head.ends_with("Error") && head.chars().all(|c| c.is_ascii_alphanumeric()) {
        return head.to_string();
    }
    "value".into()
}
