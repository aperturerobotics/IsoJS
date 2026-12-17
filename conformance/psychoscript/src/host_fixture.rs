//! The host fixture: host functions a case reaches through the `host` global when it leads with `// host: fixture`.
//! They cover the host boundary, which a program reaches only through host functions: values crossing to the host
//! (`echo`, `show`, `bump`), values crossing back (`echo`, `value`), what a host function throws (`fail`), and
//! asynchronous calls (`later`, `laterFail`, `pending`, and `away`, which another thread completes), streaming responses (`respond`), sync-thenable results
//! (`thenable`), host functions passed back (`takes`), tagged template raw strings (`tag`, `laterTag`), a namespace
//! (`ns`) and a durable function (`durable`). The IsoJS runner implements the same functions
//! (`conformance/host-fixture.go`); each must give exactly what this one does.

use std::collections::VecDeque;
use std::future::Future;
use std::pin::Pin;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::task::{Context, Poll};
use std::time::Duration;

use psychoscript::{
    Data, DurableCall, DurableFunction, Failure, HostError, HostFunction, HostResult, HostString, HostValue, HttpBody, Namespace,
    Resolved, Returned, StreamingResponse, TypedArray, TypedKind,
};

/// enabled reports whether a case asks for the fixture on one of its leading comment lines.
pub fn enabled(source: &str) -> bool {
    source.lines().take_while(|line| line.starts_with("//")).any(|line| line.trim_end() == "// host: fixture")
}

/// global is the `host` global: an object of the fixture's functions.
pub fn global() -> HostValue {
    let echo = || HostFunction::new(|args: Vec<HostValue>, _: &_| HostValue::Array(args.into_iter().map(Some).collect()));
    HostValue::object([
        ("echo", HostValue::Function(echo())),
        (
            "show",
            HostValue::Function(HostFunction::new(|args: Vec<HostValue>, _: &_| {
                HostValue::from(args.iter().map(show).collect::<Vec<_>>().join(", ").as_str())
            })),
        ),
        ("value", HostValue::Function(HostFunction::new(|args: Vec<HostValue>, _: &_| value(&name(&args))))),
        (
            "fail",
            HostValue::Function(HostFunction::new(|args: Vec<HostValue>, _: &_| -> Result<HostValue, HostValue> {
                Err(thrown(&name(&args)))
            })),
        ),
        (
            "bump",
            HostValue::Function(HostFunction::new(|args: Vec<HostValue>, _: &_| {
                for a in &args {
                    if let HostValue::TypedArray(t) = a {
                        t.with_bytes_mut(|b| b.iter_mut().for_each(|x| *x = x.wrapping_add(1)));
                    }
                }
                HostValue::Undefined
            })),
        ),
        (
            "later",
            HostValue::Function(HostFunction::new_async(|args: Vec<HostValue>, _| async move {
                Ok(HostValue::Array(args.into_iter().map(Some).collect()))
            })),
        ),
        (
            "away",
            HostValue::Function(HostFunction::new(|args: Vec<HostValue>, _: &_| {
                Returned::Pending(Box::pin(Away { args, done: Arc::new(AtomicBool::new(false)), started: false }))
            })),
        ),
        (
            "stall",
            HostValue::Function(HostFunction::new(|_: Vec<HostValue>, _: &_| {
                Returned::Pending(Box::pin(std::future::pending::<HostResult>()))
            })),
        ),
        (
            "laterFail",
            HostValue::Function(HostFunction::new_async(|args: Vec<HostValue>, _| {
                let n = name(&args);
                async move { Err(thrown(&n)) }
            })),
        ),
        (
            "pending",
            HostValue::Function(HostFunction::new(|args: Vec<HostValue>, _: &_| {
                Returned::Pending(Box::pin(async move { Ok(HostValue::Array(args.into_iter().map(Some).collect())) }))
            })),
        ),
        ("respond", HostValue::Function(HostFunction::new(|args: Vec<HostValue>, _: &_| respond(&name(&args))))),
        (
            "thenable",
            HostValue::Function(
                HostFunction::new(|args: Vec<HostValue>, _: &_| args.into_iter().next().unwrap_or_default()).thenable(),
            ),
        ),
        (
            "takes",
            HostValue::Function(
                HostFunction::new(|args: Vec<HostValue>, _: &_| {
                    HostValue::from(args.iter().map(show).collect::<Vec<_>>().join(", ").as_str())
                })
                .takes_functions(),
            ),
        ),
        ("tag", HostValue::Function(HostFunction::new(|args: Vec<HostValue>, call: &_| tagged(args, call.raw_strings())))),
        (
            "laterTag",
            HostValue::Function(HostFunction::new_async(|args: Vec<HostValue>, call| {
                let r = tagged(args, call.raw_strings());
                async move { Ok(r) }
            })),
        ),
        ("ns", HostValue::Namespace(namespace())),
        ("durable", HostValue::Durable(durable())),
    ])
}

/// durable is `host.durable`: its start fails when the first argument is "fail" and otherwise keeps how many
/// arguments it had; its wait gives "waited", that count and the arguments. It has a `kind` property.
fn durable() -> DurableFunction {
    DurableFunction::new(
        |args: Vec<HostValue>, _| {
            let fail = matches!(args.first(), Some(HostValue::String(s)) if s.to_string_lossy() == "fail");
            let n = args.len();
            async move {
                if fail {
                    return Err(HostValue::from("start failed"));
                }
                Ok(Data::String(format!("{n} args").into()))
            }
        },
        |data: Data, call: DurableCall| {
            let kept = match data {
                Data::String(s) => HostValue::String(s),
                _ => HostValue::Null,
            };
            let mut out = vec![Some(HostValue::from("waited")), Some(kept)];
            out.extend(call.args.iter().cloned().map(Some));
            async move { Ok(HostValue::Array(out)) }
        },
        |_, _| async {},
    )
    .properties([("kind", HostValue::from("durable"))])
}

/// namespace is `host.ns`: a lazy namespace whose `tools` lists and resolves functions, whose `bad` fails to list,
/// and under which any other path lists nothing and resolves to a missing failure.
fn namespace() -> Namespace {
    let joined = |path: &[HostString]| path.iter().map(|k| k.to_string_lossy()).collect::<Vec<_>>().join(".");
    Namespace::new(
        move |path| match joined(path).as_str() {
            "" => Ok(vec!["tools".into(), "bad".into(), "then".into()]),
            "tools" => Ok(vec!["echo".into(), "later".into(), "thenable".into(), "gone".into(), "durable".into()]),
            "bad" => Err(HostValue::Failure(Failure::new("Denied", "no listing").suggestions(["tools"]))),
            "then" => Err(HostValue::from("thrown text")),
            _ => Ok(Vec::new()),
        },
        move |path| match joined(path).as_str() {
            "tools.echo" => echo_fn().into(),
            "then" => echo_fn().named("then").into(),
            "tools.later" => HostFunction::new_async(|args: Vec<HostValue>, _| async move {
                Ok(HostValue::Array(args.into_iter().map(Some).collect()))
            })
            .into(),
            "tools.durable" => durable().into(),
            "tools.thenable" => {
                HostFunction::new(|args: Vec<HostValue>, _: &_| args.into_iter().next().unwrap_or_default())
                    .thenable()
                    .into()
            }
            p => Resolved::Missing(Failure::missing(format!("no function at {p}")).suggestions(["tools.echo"])),
        },
    )
}

/// tagged is what a tag gets: its raw strings (null for none), then its arguments.
fn tagged(args: Vec<HostValue>, raw: Option<Vec<HostString>>) -> HostValue {
    let raw = match raw {
        Some(raw) => HostValue::Array(raw.into_iter().map(|s| Some(HostValue::String(s))).collect()),
        None => HostValue::Null,
    };
    HostValue::Array(std::iter::once(Some(raw)).chain(args.into_iter().map(Some)).collect())
}

/// respond is the canned streaming response `name`, which the program gets from `host.respond(name)`.
fn respond(name: &str) -> HostValue {
    let body = |chunks: &[&[u8]], fail: Option<&str>, slow: bool| -> Option<Box<dyn HttpBody>> {
        Some(Box::new(Chunks {
            chunks: chunks.iter().map(|c| c.to_vec()).collect(),
            fail: fail.map(|m| HostValue::Error(Box::new(HostError::named("TypeError", m)))),
            slow,
            waited: false,
        }))
    };
    let r = match name {
        "text" => StreamingResponse::new(200, body(&[b"hel", b"lo"], None, false))
            .with_url("https://example.com/a")
            .with_status_text("OK")
            .with_header("content-type", "text/plain")
            .with_header("x-a", "1, 2"),
        "json" => StreamingResponse::new(200, body(&[b"{\"a\":[1,", b"2],\"b\":\"\\u00e9\",\"a\":3}"], None, false)),
        "bad-json" => StreamingResponse::new(200, body(&[b"{\"a\":}"], None, false)),
        "bom" => StreamingResponse::new(200, body(&[b"\xef\xbb\xbfh", b"i\xff"], None, false)),
        "empty" => StreamingResponse::new(204, None).with_status_text("No Content"),
        "fail" => StreamingResponse::new(200, body(&[b"ab"], Some("broken body"), false)),
        "slow" => StreamingResponse::new(200, body(&[b"a", b"b", b"c"], None, true)),
        "redirected" => StreamingResponse::new(404, body(&[], None, false))
            .with_type("basic")
            .with_url("https://example.com/b")
            .with_status_text("Not Found")
            .with_redirected(true),
        _ => StreamingResponse::new(500, None),
    };
    HostValue::Response(r)
}

/// Away is a call another thread completes: its first poll starts the thread, which marks it done and wakes the
/// run a moment later, so the run parks waiting for it as it would for a host's I/O.
struct Away {
    args: Vec<HostValue>,
    done: Arc<AtomicBool>,
    started: bool,
}

impl Future for Away {
    type Output = Result<HostValue, HostValue>;

    fn poll(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<Self::Output> {
        if self.done.load(Ordering::Acquire) {
            let args = std::mem::take(&mut self.args);
            return Poll::Ready(Ok(HostValue::Array(args.into_iter().map(Some).collect())));
        }
        if !self.started {
            self.started = true;
            let (done, waker) = (self.done.clone(), cx.waker().clone());
            std::thread::spawn(move || {
                std::thread::sleep(Duration::from_millis(2));
                done.store(true, Ordering::Release);
                waker.wake();
            });
        }
        Poll::Pending
    }
}

/// Chunks is a response body of fixed chunks, failing with `fail` after them when set. A slow one is not ready the
/// first time each chunk is asked for, waking its reader at once.
struct Chunks {
    chunks: VecDeque<Vec<u8>>,
    fail: Option<HostValue>,
    slow: bool,
    waited: bool,
}

impl HttpBody for Chunks {
    fn poll_chunk(&mut self, cx: &mut Context<'_>) -> Poll<Option<Result<Vec<u8>, HostValue>>> {
        if self.slow && !self.waited {
            self.waited = true;
            cx.waker().wake_by_ref();
            return Poll::Pending;
        }
        self.waited = false;
        if let Some(c) = self.chunks.pop_front() {
            return Poll::Ready(Some(Ok(c)));
        }
        Poll::Ready(self.fail.take().map(Err))
    }
}

/// name is a call's first argument as text, or empty.
fn name(args: &[HostValue]) -> String {
    args.first().and_then(|a| a.as_str()).unwrap_or_default().to_string()
}

/// value is the canned host value `name`, which the program gets from `host.value(name)`.
fn value(name: &str) -> HostValue {
    let s = |t: &str| HostValue::from(t);
    let n = HostValue::Number;
    match name {
        "date" => HostValue::Date(1.5e12),
        "nan-date" => HostValue::Date(f64::NAN),
        "far-date" => HostValue::Date(9e15),
        "regexp" => HostValue::RegExp { source: "a+(b)".into(), flags: "gi".into() },
        "bad-regexp" => HostValue::RegExp { source: "(".into(), flags: String::new() },
        "bad-flags" => HostValue::RegExp { source: "a".into(), flags: "gg".into() },
        "url" => HostValue::Url("https://user@example.com:8080/a/b?c=1#d".into()),
        "bad-url" => HostValue::Url("not a url".into()),
        "params" => HostValue::SearchParams(vec![("a".into(), "1".into()), ("b".into(), "x y".into())]),
        "headers" => HostValue::Headers(vec![
            ("Content-Type".into(), " text/plain\t".into()),
            ("X-Two".into(), "a".into()),
            ("x-two".into(), "b".into()),
        ]),
        "bytes" => HostValue::Bytes(vec![1, 2, 255]),
        "buffer" => HostValue::Buffer(vec![104, 105]),
        "f32" => HostValue::TypedArray(TypedArray::from_f32(&[1.5, -2.0])),
        "u16" => HostValue::TypedArray(TypedArray::new(TypedKind::U16, vec![1, 0, 2, 1]).unwrap()),
        "u8-typed" => HostValue::TypedArray(TypedArray::new(TypedKind::U8, vec![7, 8]).unwrap()),
        "arraybuffer" => HostValue::TypedArray(TypedArray::new(TypedKind::ArrayBuffer, vec![1, 2, 3]).unwrap()),
        "map" => HostValue::Map(vec![(s("a"), n(1.0)), (HostValue::object::<&str>([]), HostValue::array([]))]),
        "set" => HostValue::Set(vec![n(1.0), s("x"), HostValue::Null, n(1.0)]),
        "holes" => HostValue::Array(vec![Some(n(1.0)), None, Some(n(3.0)), None]),
        "lone" => HostValue::String(HostString::from_utf16(&[0xD800, 0x61])),
        "undefined" => HostValue::Undefined,
        "error" => HostValue::Error(Box::new(rich_error())),
        "custom-error" => HostValue::Error(Box::new(HostError::named("MyError", "mine").with_field("code", n(7.0)))),
        "uri-error" => HostValue::Error(Box::new(HostError::named("URIError", "bad uri"))),
        "aggregate-error" => HostValue::Error(Box::new(HostError::named("AggregateError", "many"))),
        "bad-cause" => HostValue::Error(Box::new(
            HostError::named("Error", "e").with_cause(HostValue::FunctionMarker).with_field("ok", n(1.0)).with_field(
                "bad",
                HostValue::Url("nope".into()),
            ),
        )),
        "located" => HostError::located("RangeError", "as a value"),
        "failure" => HostValue::Failure(Failure::new("Quota", "over quota").suggestions(["wait", "pay"])),
        "functions" => HostValue::object([
            ("f", HostValue::Function(echo_fn())),
            (
                "g",
                HostValue::Function(
                    echo_fn().named("custom").length(2).properties([("k", n(1.0)), ("inner", HostValue::array([s("x")]))]),
                ),
            ),
            ("",
                HostValue::Function(echo_fn()),
            ),
        ]),
        "durable" => HostValue::Durable(durable()),
        "marker" => HostValue::FunctionMarker,
        "nested-marker" => HostValue::object([("a", HostValue::array([n(1.0), HostValue::FunctionMarker]))]),
        "namespace" => HostValue::Namespace(Namespace::new(|_| Ok(Vec::new()), |_| Failure::missing("none"))),
        "deep" => {
            let mut v = n(0.0);
            for _ in 0..40 {
                v = HostValue::array([v]);
            }
            v
        }
        "deep-object" => {
            let mut v = n(0.0);
            for _ in 0..40 {
                v = HostValue::object([("k", v)]);
            }
            v
        }
        "nested" => HostValue::object([
            ("list", HostValue::array([n(1.0), HostValue::Date(0.0), HostValue::Url("bad".into())])),
        ]),
        _ => HostValue::Undefined,
    }
}

/// echo_fn is a host function that gives back its arguments as an array.
fn echo_fn() -> HostFunction {
    HostFunction::new(|args: Vec<HostValue>, _: &_| HostValue::Array(args.into_iter().map(Some).collect()))
}

/// rich_error is an error with a cause and fields, some of which the program never sees.
fn rich_error() -> HostError {
    HostError::named("TypeError", "bad")
        .with_cause(HostValue::Error(Box::new(HostError::named("RangeError", "inner").with_field("depth", HostValue::Number(2.0)))))
        .with_field("code", HostValue::from("E_BAD"))
        .with_field("stack", HostValue::from("not this stack"))
        .with_field("message", HostValue::from("not this message"))
        .with_field("constructor", HostValue::Number(1.0))
        .with_field("fn", HostValue::Function(echo_fn()))
        .with_field("detail", HostValue::object([("a", HostValue::Date(0.0))]))
        .with_field("when", HostValue::Date(86_400_000.0))
}

/// thrown is what `host.fail(name)` throws. `"kind:<k>"` is a failure of kind k, so a case can name each of the
/// language's own kinds.
fn thrown(name: &str) -> HostValue {
    if let Some(k) = name.strip_prefix("kind:") {
        return HostValue::Failure(Failure::new(k, format!("failure of kind {k}")));
    }
    match name {
        "error" => HostValue::Error(Box::new(rich_error())),
        "located" => HostValue::Located(Box::new(HostError::named("RangeError", "at the call").with_field("code", HostValue::Number(7.0)))),
        "located-custom" => HostError::located("Oops", "custom name"),
        "located-syntax" => HostError::located("SyntaxError", "bad syntax"),
        "failure" => HostValue::Failure(Failure::new("Quota", "over quota").suggestions(["wait", "pay"])),
        "failure-exec" => HostValue::Failure(Failure::new("ExecutionFailure", "plain failure")),
        "failure-type" => HostValue::Failure(Failure::new("InvalidDataValue", "bad data")),
        "string" => HostValue::from("boom"),
        "number" => HostValue::Number(4.0),
        "object" => HostValue::object([("why", HostValue::from("because"))]),
        "marker" => HostValue::FunctionMarker,
        "bad-url" => HostValue::Url("not a url".into()),
        "undefined" => HostValue::Undefined,
        _ => HostValue::Error(Box::new(HostError::new(format!("unknown {name}")))),
    }
}

/// show renders a host value exactly, so a case sees what crossed: its kind, and each part of it.
pub fn show(v: &HostValue) -> String {
    match v {
        HostValue::Undefined => "undefined".into(),
        HostValue::Null => "null".into(),
        HostValue::Bool(b) => b.to_string(),
        HostValue::Number(x) => num(*x),
        HostValue::String(s) => quote(s),
        HostValue::Array(items) => {
            let parts: Vec<_> = items.iter().map(|i| i.as_ref().map_or_else(|| "<hole>".into(), show)).collect();
            format!("[{}]", parts.join(", "))
        }
        HostValue::Object(fields) => {
            let parts: Vec<_> = fields.iter().map(|(k, v)| format!("{}: {}", quote(k), show(v))).collect();
            format!("{{{}}}", parts.join(", "))
        }
        HostValue::Map(entries) => {
            let parts: Vec<_> = entries.iter().map(|(k, v)| format!("{} => {}", show(k), show(v))).collect();
            format!("Map{{{}}}", parts.join(", "))
        }
        HostValue::Set(items) => format!("Set{{{}}}", items.iter().map(show).collect::<Vec<_>>().join(", ")),
        HostValue::Function(f) => format!("Function({})", quote(&HostString::from(f.name()))),
        HostValue::Error(e) => format!("Error{}", error(e)),
        HostValue::Located(e) => format!("Located{}", error(e)),
        HostValue::Failure(f) => {
            let s: Vec<_> = f.suggestions.iter().map(quote).collect();
            format!("Failure({}, {}, [{}])", quote(&HostString::from(f.kind.as_str())), quote(&f.message), s.join(", "))
        }
        HostValue::Date(t) => format!("Date({})", num(*t)),
        HostValue::RegExp { source, flags } => {
            format!("RegExp({}, {})", quote(source), quote(&HostString::from(flags.as_str())))
        }
        HostValue::Url(href) => format!("Url({})", quote(&HostString::from(href.as_str()))),
        HostValue::SearchParams(list) => format!("SearchParams{}", pairs(list)),
        HostValue::Headers(list) => format!("Headers{}", pairs(list)),
        HostValue::Bytes(b) => format!("Bytes{}", bytes(b)),
        HostValue::Buffer(b) => format!("Buffer{}", bytes(b)),
        HostValue::TypedArray(t) => {
            let values: Vec<_> = t.values().into_iter().map(num).collect();
            format!("{}[{}]", t.kind().name(), values.join(", "))
        }
        HostValue::FunctionMarker => "FunctionMarker".into(),
        _ => "Other".into(),
    }
}

/// error renders an error's name, message, cause and fields.
fn error(e: &HostError) -> String {
    let cause = e.cause.as_deref().map_or_else(|| "none".into(), show);
    let fields: Vec<_> = e.fields.iter().map(|(k, v)| format!("{}: {}", quote(k), show(v))).collect();
    format!("({}, {}, cause {}, {{{}}})", quote(&e.name), quote(&e.message), cause, fields.join(", "))
}

/// pairs renders name-value pairs.
fn pairs(list: &[(String, String)]) -> String {
    let parts: Vec<_> = list
        .iter()
        .map(|(k, v)| format!("{}: {}", quote(&HostString::from(k.as_str())), quote(&HostString::from(v.as_str()))))
        .collect();
    format!("[{}]", parts.join(", "))
}

/// bytes renders bytes as their numbers.
fn bytes(b: &[u8]) -> String {
    format!("[{}]", b.iter().map(u8::to_string).collect::<Vec<_>>().join(", "))
}

/// num renders a number as the shortest decimal that reads back as it, without an exponent.
fn num(x: f64) -> String {
    if x.is_nan() {
        "NaN".into()
    } else if x.is_infinite() {
        if x > 0.0 { "Infinity".into() } else { "-Infinity".into() }
    } else {
        format!("{x}")
    }
}

/// quote renders text in double quotes by its UTF-16 code units: printable ASCII as itself but for `"` and `\`, and
/// any other unit as `\uXXXX`, so lone surrogates show.
fn quote(s: &HostString) -> String {
    let mut out = String::from("\"");
    for u in s.to_utf16().iter() {
        match *u {
            0x22 => out.push_str("\\\""),
            0x5c => out.push_str("\\\\"),
            0x20..=0x7e => out.push(*u as u8 as char),
            u => out.push_str(&format!("\\u{u:04x}")),
        }
    }
    out.push('"');
    out
}
