//! Runs IsoJS conformance cases on psychoscript, the Rust reference IsoJS ports.
//!
//! Usage: `psychoscript-conformance [--record] [--repeat N] <case.js>...`
//!
//! For each case it prints one JSON line `{"name", "output", "ms"}` to stdout. `output` is the case's normalized
//! output (see `conformance/README.md`): its log lines, then `=> <json>` for a non-null result, then `!! <kind>` when
//! the run fails. `ms` holds `N` timings of compiling and running the case in a fresh run. With `--record` the output
//! is also written beside the case as `<case>.out`, the file the IsoJS side compares against.

use std::{fs, path::Path, process::ExitCode, time::Instant};

use psychoscript::{Diagnostic, DiagnosticKind, Limits, Outcome, Runtime};

/// TIMEOUT_MS bounds one run of a case.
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
    let runtime = Runtime::make().limits(Limits { timeout_ms: Some(TIMEOUT_MS), ..Default::default() });
    for file in &files {
        let source = match fs::read_to_string(file) {
            Ok(s) => s,
            Err(err) => {
                eprintln!("{file}: {err}");
                return ExitCode::FAILURE;
            }
        };
        let output = normalize(&runtime.execute(source.as_str()));
        let mut ms = Vec::with_capacity(repeat);
        for _ in 0..repeat {
            let start = Instant::now();
            let _ = runtime.execute(source.as_str());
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
