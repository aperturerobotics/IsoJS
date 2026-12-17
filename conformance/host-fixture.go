package conformance

import (
	"context"
	"encoding/binary"
	"math"
	"strconv"
	"strings"

	"github.com/aperturerobotics/isojs/hostfunc"
)

// host-fixture.go is the host fixture: host functions a case reaches through
// the host global when it leads with "// host: fixture". It mirrors the
// reference runner's conformance/psychoscript/src/host_fixture.rs, and each
// function must give exactly what that one does: echo, show and bump cover
// values crossing to the host, echo and value values crossing back, fail what
// a host function throws, later, laterFail, pending and away asynchronous
// calls (the reference completes away on another thread; IsoJS runs every
// asynchronous call on a goroutine already), respond streaming responses,
// thenable sync-thenable results, takes host functions passed back, and tag
// and laterTag tagged template raw strings.

// hostFixtureEnabled reports whether a case asks for the fixture on one of
// its leading comment lines.
func hostFixtureEnabled(source string) bool {
	return leadingDirective(source, "// host: fixture")
}

// leadingDirective reports whether one of the case's leading comment lines
// is directive. "// lang: typescript" compiles the case in erasable
// TypeScript mode, as the reference runner's typescript does.
func leadingDirective(source, directive string) bool {
	for _, line := range strings.Split(source, "\n") {
		if !strings.HasPrefix(line, "//") {
			return false
		}
		if strings.TrimRight(line, " \t\r") == directive {
			return true
		}
	}
	return false
}

// hostFixture is the host global: an object of the fixture's functions.
func hostFixture() hostfunc.HostValue {
	fn := func(f func(args []hostfunc.HostValue) hostfunc.Returned) hostfunc.HostValue {
		return hostfunc.HostValue{Kind: hostfunc.HostKindFunction, FuncVal: hostfunc.NewHostFunction(func(args []hostfunc.HostValue, _ *hostfunc.Call) hostfunc.Returned {
			return f(args)
		})}
	}
	async := func(f func(args []hostfunc.HostValue) hostfunc.HostResult) hostfunc.HostValue {
		body := func(_ context.Context, args []hostfunc.HostValue, _ *hostfunc.Call) hostfunc.HostResult {
			return f(args)
		}
		return hostfunc.HostValue{Kind: hostfunc.HostKindFunction, FuncVal: hostfunc.NewAsyncHostFunction(body)}
	}
	return obj(
		prop("echo", fn(func(args []hostfunc.HostValue) hostfunc.Returned {
			return hostfunc.ReturnValue(arrayOf(args))
		})),
		prop("show", fn(func(args []hostfunc.HostValue) hostfunc.Returned {
			parts := make([]string, len(args))
			for i := range args {
				parts[i] = show(&args[i])
			}
			return hostfunc.ReturnValue(hostfunc.StringValue(strings.Join(parts, ", ")))
		})),
		prop("value", fn(func(args []hostfunc.HostValue) hostfunc.Returned {
			return hostfunc.ReturnValue(fixtureValue(firstName(args)))
		})),
		prop("fail", fn(func(args []hostfunc.HostValue) hostfunc.Returned {
			return hostfunc.ReturnNow(hostfunc.ErrResult(fixtureThrown(firstName(args))))
		})),
		prop("bump", fn(func(args []hostfunc.HostValue) hostfunc.Returned {
			for _, a := range args {
				if a.Kind == hostfunc.HostKindTypedArray && a.TypedVal != nil {
					a.TypedVal.WithBytesMut(func(b []byte) {
						for i := range b {
							b[i]++
						}
					})
				}
			}
			return hostfunc.ReturnValue(hostfunc.UndefinedValue())
		})),
		prop("later", async(func(args []hostfunc.HostValue) hostfunc.HostResult {
			return hostfunc.OkResult(arrayOf(args))
		})),
		prop("away", async(func(args []hostfunc.HostValue) hostfunc.HostResult {
			return hostfunc.OkResult(arrayOf(args))
		})),
		prop("laterFail", async(func(args []hostfunc.HostValue) hostfunc.HostResult {
			return hostfunc.ErrResult(fixtureThrown(firstName(args)))
		})),
		prop("stall", fnValue(hostfunc.NewTaskHostFunction(func([]hostfunc.HostValue) hostfunc.Task {
			return stallTask{}
		}))),
		prop("pending", fn(func(args []hostfunc.HostValue) hostfunc.Returned {
			return hostfunc.ReturnPending(func(context.Context) hostfunc.HostResult {
				return hostfunc.OkResult(arrayOf(args))
			})
		})),
		prop("respond", fn(func(args []hostfunc.HostValue) hostfunc.Returned {
			return hostfunc.ReturnValue(hostfunc.HostValue{Kind: hostfunc.HostResponse, ResponseVal: respond(firstName(args))})
		})),
		prop("thenable", funcValue(hostfunc.NewHostFunction(func(args []hostfunc.HostValue, _ *hostfunc.Call) hostfunc.Returned {
			if len(args) == 0 {
				return hostfunc.ReturnValue(hostfunc.UndefinedValue())
			}
			return hostfunc.ReturnValue(args[0])
		}).Thenable())),
		prop("takes", funcValue(hostfunc.NewHostFunction(func(args []hostfunc.HostValue, _ *hostfunc.Call) hostfunc.Returned {
			parts := make([]string, len(args))
			for i := range args {
				parts[i] = show(&args[i])
			}
			return hostfunc.ReturnValue(hostfunc.StringValue(strings.Join(parts, ", ")))
		}).TakesFunctions())),
		prop("tag", funcValue(hostfunc.NewHostFunction(func(args []hostfunc.HostValue, call *hostfunc.Call) hostfunc.Returned {
			return hostfunc.ReturnValue(tagged(args, call))
		}))),
		prop("laterTag", funcValue(hostfunc.NewAsyncHostFunction(func(_ context.Context, args []hostfunc.HostValue, call *hostfunc.Call) hostfunc.HostResult {
			return hostfunc.OkResult(tagged(args, call))
		}))),
		prop("ns", hostfunc.HostValue{Kind: hostfunc.HostKindNamespace, NamespaceVal: fixtureNamespace()}),
		prop("durable", hostfunc.HostValue{Kind: hostfunc.HostKindDurable, DurableVal: fixtureDurable()}),
	)
}

// fixtureDurable is host.durable: its start fails when the first argument
// is "fail" and otherwise keeps how many arguments it had; its wait gives
// "waited", that count and the arguments. It has a kind property.
func fixtureDurable() *hostfunc.DurableFunction {
	start := func(_ context.Context, args []hostfunc.HostValue, _ *hostfunc.Call) (any, *hostfunc.HostValue) {
		if len(args) != 0 && args[0].Kind == hostfunc.HostKindString && args[0].StrVal.ToStringLossy() == "fail" {
			e := hostfunc.StringValue("start failed")
			return nil, &e
		}
		return strconv.Itoa(len(args)) + " args", nil
	}
	wait := func(_ context.Context, data any, call hostfunc.DurableCall) hostfunc.HostResult {
		kept, _ := data.(string)
		out := append([]hostfunc.HostValue{hostfunc.StringValue("waited"), hostfunc.StringValue(kept)}, call.Args...)
		return hostfunc.OkResult(arrayOf(out))
	}
	cancel := func(context.Context, any, hostfunc.DurableCall) {}
	return hostfunc.NewDurableFunction(start, wait, cancel).Properties(prop("kind", hostfunc.StringValue("durable")))
}

// fixtureNamespace is host.ns: a lazy namespace whose tools lists and
// resolves functions, whose bad fails to list, and under which any other
// path lists nothing and resolves to a missing failure.
func fixtureNamespace() *hostfunc.Namespace {
	// Paths join with dots; names are host strings.
	joined := func(path []hostfunc.HostString) string {
		parts := make([]string, len(path))
		for i, k := range path {
			parts[i] = k.ToStringLossy()
		}
		return strings.Join(parts, ".")
	}
	names := func(names ...string) []hostfunc.HostString {
		out := make([]hostfunc.HostString, len(names))
		for i, n := range names {
			out[i] = hostfunc.NewHostString(n)
		}
		return out
	}

	// List and resolve by the joined path.
	keys := func(path []hostfunc.HostString) ([]hostfunc.HostString, *hostfunc.HostValue) {
		switch joined(path) {
		case "":
			return names("tools", "bad", "then"), nil
		case "tools":
			return names("echo", "later", "thenable", "gone", "durable"), nil
		case "bad":
			e := hostfunc.HostValue{Kind: hostfunc.HostKindFailure, FailureVal: hostfunc.NewFailure("Denied", "no listing").WithSuggestions("tools")}
			return nil, &e
		case "then":
			e := hostfunc.StringValue("thrown text")
			return nil, &e
		}
		return nil, nil
	}
	resolve := func(path []hostfunc.HostString) hostfunc.Resolved {
		fn := func(f *hostfunc.HostFunction) hostfunc.Resolved {
			return hostfunc.Resolved{Kind: hostfunc.ResolvedFunction, Function: f}
		}
		switch p := joined(path); p {
		case "tools.echo":
			return fn(echoFn())
		case "then":
			return fn(echoFn().Named("then"))
		case "tools.durable":
			return hostfunc.Resolved{Kind: hostfunc.ResolvedDurable, Durable: fixtureDurable()}
		case "tools.later":
			return fn(hostfunc.NewAsyncHostFunction(func(_ context.Context, args []hostfunc.HostValue, _ *hostfunc.Call) hostfunc.HostResult {
				return hostfunc.OkResult(arrayOf(args))
			}))
		case "tools.thenable":
			return fn(hostfunc.NewHostFunction(func(args []hostfunc.HostValue, _ *hostfunc.Call) hostfunc.Returned {
				if len(args) == 0 {
					return hostfunc.ReturnValue(hostfunc.UndefinedValue())
				}
				return hostfunc.ReturnValue(args[0])
			}).Thenable())
		default:
			return hostfunc.Resolved{Kind: hostfunc.ResolvedMissing, Missing: hostfunc.MissingFailure("no function at " + p).WithSuggestions("tools.echo")}
		}
	}
	return hostfunc.NewNamespace(keys, resolve)
}

// funcValue is host function f as a value.
func funcValue(f *hostfunc.HostFunction) hostfunc.HostValue {
	return hostfunc.HostValue{Kind: hostfunc.HostKindFunction, FuncVal: f}
}

// tagged is what a tag gets: its raw strings (null for none), then its
// arguments.
func tagged(args []hostfunc.HostValue, call *hostfunc.Call) hostfunc.HostValue {
	raw := hostfunc.NullValue()
	if strs, ok := call.RawStrings(); ok {
		items := make([]hostfunc.HostValue, len(strs))
		for i, s := range strs {
			items[i] = hostfunc.HostValue{Kind: hostfunc.HostKindString, StrVal: s}
		}
		raw = arrayOf(items)
	}
	return arrayOf(append([]hostfunc.HostValue{raw}, args...))
}

// respond is the canned streaming response name, which the program gets from
// host.respond(name).
func respond(name string) *hostfunc.StreamingResponse {
	body := func(fail string, slow bool, chunks ...string) hostfunc.HttpBody {
		b := &chunkBody{slow: slow}
		for _, c := range chunks {
			b.chunks = append(b.chunks, []byte(c))
		}
		if fail != "" {
			e := hostfunc.ErrorValue(hostfunc.NamedHostError("TypeError", fail))
			b.fail = &e
		}
		return b
	}
	switch name {
	case "text":
		return hostfunc.NewStreamingResponse(200, body("", false, "hel", "lo")).
			WithURL("https://example.com/a").
			WithStatusText("OK").
			WithHeader("content-type", "text/plain").
			WithHeader("x-a", "1, 2")
	case "json":
		return hostfunc.NewStreamingResponse(200, body("", false, `{"a":[1,`, `2],"b":"\u00e9","a":3}`))
	case "bad-json":
		return hostfunc.NewStreamingResponse(200, body("", false, `{"a":}`))
	case "bom":
		return hostfunc.NewStreamingResponse(200, body("", false, "\xef\xbb\xbfh", "i\xff"))
	case "empty":
		return hostfunc.NewStreamingResponse(204, nil).WithStatusText("No Content")
	case "fail":
		return hostfunc.NewStreamingResponse(200, body("broken body", false, "ab"))
	case "slow":
		return hostfunc.NewStreamingResponse(200, body("", true, "a", "b", "c"))
	case "redirected":
		return hostfunc.NewStreamingResponse(404, body("", false)).
			WithType("basic").
			WithURL("https://example.com/b").
			WithStatusText("Not Found").
			WithRedirected(true)
	}
	return hostfunc.NewStreamingResponse(500, nil)
}

// chunkBody is a response body of fixed chunks, failing with fail after them
// when set. A slow one is not ready the first time each chunk is asked for,
// waking its reader at once.
type chunkBody struct {
	chunks [][]byte
	fail   *hostfunc.HostValue
	slow   bool
	waited bool
}

// PollChunk answers the next chunk, the failure, or the end.
func (b *chunkBody) PollChunk(wake func()) ([]byte, bool, *hostfunc.HostValue, bool) {
	// A slow body pends once before each answer.
	if b.slow && !b.waited {
		b.waited = true
		wake()
		return nil, false, nil, false
	}
	b.waited = false
	if len(b.chunks) != 0 {
		c := b.chunks[0]
		b.chunks = b.chunks[1:]
		return c, true, nil, true
	}
	fail := b.fail
	b.fail = nil
	return nil, false, fail, true
}

// NextChunk is PollChunk for a reader that blocks; the fixture never pends
// for long, so it polls until an answer.
func (b *chunkBody) NextChunk(context.Context) ([]byte, bool, *hostfunc.HostValue) {
	for {
		if c, ok, fail, ready := b.PollChunk(func() {}); ready {
			return c, ok, fail
		}
	}
}

// Cancel drops the rest of the body.
func (b *chunkBody) Cancel(hostfunc.HostValue) {
	b.chunks, b.fail = nil, nil
}

// firstName is a call's first argument as text, or empty.
func firstName(args []hostfunc.HostValue) string {
	if len(args) == 0 {
		return ""
	}
	s, _ := args[0].AsStr()
	return s
}

// prop is the property key: val.
func prop(key string, val hostfunc.HostValue) hostfunc.HostProperty {
	return hostfunc.HostProperty{Key: hostfunc.NewHostString(key), Value: val}
}

// obj is an object of props.
func obj(props ...hostfunc.HostProperty) hostfunc.HostValue {
	return hostfunc.ObjectValue(props...)
}

// arrayOf is an array of vals with no holes.
func arrayOf(vals []hostfunc.HostValue) hostfunc.HostValue {
	items := make([]*hostfunc.HostValue, len(vals))
	for i := range vals {
		items[i] = &vals[i]
	}
	return hostfunc.HostValue{Kind: hostfunc.HostArray, ArrayVal: items}
}

// arr is an array of vals.
func arr(vals ...hostfunc.HostValue) hostfunc.HostValue { return arrayOf(vals) }

// typed is a typed array of kind over data.
func typed(kind hostfunc.TypedKind, data []byte) hostfunc.HostValue {
	t, _ := hostfunc.NewTypedArray(kind, data)
	return hostfunc.HostValue{Kind: hostfunc.HostKindTypedArray, TypedVal: t}
}

// errValue is error e as a value.
func errValue(e *hostfunc.HostError) hostfunc.HostValue { return hostfunc.ErrorValue(e) }

// located is error e as a located value.
func located(e *hostfunc.HostError) hostfunc.HostValue {
	return hostfunc.HostValue{Kind: hostfunc.HostKindLocated, ErrVal: e}
}

// failure is a failure as a value.
func failure(f *hostfunc.Failure) hostfunc.HostValue {
	return hostfunc.HostValue{Kind: hostfunc.HostKindFailure, FailureVal: f}
}

// echoFn is a host function that gives back its arguments as an array.
func echoFn() *hostfunc.HostFunction {
	return hostfunc.NewHostFunction(func(args []hostfunc.HostValue, _ *hostfunc.Call) hostfunc.Returned {
		return hostfunc.ReturnValue(arrayOf(args))
	})
}

// fnValue is host function f as a value.
func fnValue(f *hostfunc.HostFunction) hostfunc.HostValue {
	return hostfunc.HostValue{Kind: hostfunc.HostKindFunction, FuncVal: f}
}

// fixtureValue is the canned host value name, which the program gets from
// host.value(name).
func fixtureValue(name string) hostfunc.HostValue {
	// Name the constructors the table uses, then give the named value.
	s, n := hostfunc.StringValue, hostfunc.NumberValue
	date := func(t float64) hostfunc.HostValue { return hostfunc.HostValue{Kind: hostfunc.HostDate, NumVal: t} }
	re := func(source, flags string) hostfunc.HostValue {
		return hostfunc.HostValue{Kind: hostfunc.HostRegExp, StrVal: hostfunc.NewHostString(source), RegExpFlags: flags}
	}
	url := func(href string) hostfunc.HostValue { return hostfunc.HostValue{Kind: hostfunc.HostURL, URLVal: href} }
	switch name {
	case "date":
		return date(1.5e12)
	case "nan-date":
		return date(math.NaN())
	case "far-date":
		return date(9e15)
	case "regexp":
		return re("a+(b)", "gi")
	case "bad-regexp":
		return re("(", "")
	case "bad-flags":
		return re("a", "gg")
	case "url":
		return url("https://user@example.com:8080/a/b?c=1#d")
	case "bad-url":
		return url("not a url")
	case "params":
		return hostfunc.HostValue{Kind: hostfunc.HostSearchParams, PairsVal: []hostfunc.NameValue{{Name: "a", Value: "1"}, {Name: "b", Value: "x y"}}}
	case "headers":
		return hostfunc.HostValue{Kind: hostfunc.HostHeaders, PairsVal: []hostfunc.NameValue{
			{Name: "Content-Type", Value: " text/plain\t"}, {Name: "X-Two", Value: "a"}, {Name: "x-two", Value: "b"},
		}}
	case "bytes":
		return hostfunc.HostValue{Kind: hostfunc.HostBytes, BytesVal: []byte{1, 2, 255}}
	case "buffer":
		return hostfunc.HostValue{Kind: hostfunc.HostBuffer, BytesVal: []byte{104, 105}}
	case "f32":
		b := make([]byte, 8)
		binary.LittleEndian.PutUint32(b, math.Float32bits(1.5))
		binary.LittleEndian.PutUint32(b[4:], math.Float32bits(-2))
		return typed(hostfunc.TypedKindFloat32, b)
	case "u16":
		return typed(hostfunc.TypedKindUint16, []byte{1, 0, 2, 1})
	case "u8-typed":
		return typed(hostfunc.TypedKindUint8, []byte{7, 8})
	case "arraybuffer":
		return typed(hostfunc.TypedKindArrayBuffer, []byte{1, 2, 3})
	case "map":
		return hostfunc.HostValue{Kind: hostfunc.HostMap, MapVal: []hostfunc.HostEntry{{Key: s("a"), Value: n(1)}, {Key: obj(), Value: arr()}}}
	case "set":
		return hostfunc.HostValue{Kind: hostfunc.HostSet, SetVal: []hostfunc.HostValue{n(1), s("x"), hostfunc.NullValue(), n(1)}}
	case "holes":
		one, three := n(1), n(3)
		return hostfunc.HostValue{Kind: hostfunc.HostArray, ArrayVal: []*hostfunc.HostValue{&one, nil, &three, nil}}
	case "lone":
		return hostfunc.HostValue{Kind: hostfunc.HostKindString, StrVal: hostfunc.HostStringFromUTF16([]uint16{0xD800, 0x61})}
	case "undefined":
		return hostfunc.UndefinedValue()
	case "error":
		return errValue(richError())
	case "custom-error":
		return errValue(hostfunc.NamedHostError("MyError", "mine").WithField("code", n(7)))
	case "uri-error":
		return errValue(hostfunc.NamedHostError("URIError", "bad uri"))
	case "aggregate-error":
		return errValue(hostfunc.NamedHostError("AggregateError", "many"))
	case "bad-cause":
		return errValue(hostfunc.NamedHostError("Error", "e").
			WithCause(hostfunc.HostValue{Kind: hostfunc.HostFunctionMarker}).
			WithField("ok", n(1)).
			WithField("bad", url("nope")))
	case "located":
		return located(hostfunc.NamedHostError("RangeError", "as a value"))
	case "failure":
		return failure(hostfunc.NewFailure("Quota", "over quota").WithSuggestions("wait", "pay"))
	case "functions":
		return obj(
			prop("f", fnValue(echoFn())),
			prop("g", fnValue(echoFn().Named("custom").Length(2).Properties(prop("k", n(1)), prop("inner", arr(s("x")))))),
			prop("", fnValue(echoFn())),
		)
	case "durable":
		return hostfunc.HostValue{Kind: hostfunc.HostKindDurable, DurableVal: fixtureDurable()}
	case "marker":
		return hostfunc.HostValue{Kind: hostfunc.HostFunctionMarker}
	case "nested-marker":
		return obj(prop("a", arr(n(1), hostfunc.HostValue{Kind: hostfunc.HostFunctionMarker})))
	case "namespace":
		ns := hostfunc.NewNamespace(
			func([]hostfunc.HostString) ([]hostfunc.HostString, *hostfunc.HostValue) { return nil, nil },
			func([]hostfunc.HostString) hostfunc.Resolved {
				return hostfunc.ResolveMissing(hostfunc.MissingFailure("none"))
			},
		)
		return hostfunc.HostValue{Kind: hostfunc.HostKindNamespace, NamespaceVal: ns}
	case "deep":
		v := n(0)
		for range 40 {
			v = arr(v)
		}
		return v
	case "deep-object":
		v := n(0)
		for range 40 {
			v = obj(prop("k", v))
		}
		return v
	case "nested":
		return obj(prop("list", arr(n(1), date(0), url("bad"))))
	}
	return hostfunc.UndefinedValue()
}

// richError is an error with a cause and fields, some of which the program
// never sees.
func richError() *hostfunc.HostError {
	return hostfunc.NamedHostError("TypeError", "bad").
		WithCause(errValue(hostfunc.NamedHostError("RangeError", "inner").WithField("depth", hostfunc.NumberValue(2)))).
		WithField("code", hostfunc.StringValue("E_BAD")).
		WithField("stack", hostfunc.StringValue("not this stack")).
		WithField("message", hostfunc.StringValue("not this message")).
		WithField("constructor", hostfunc.NumberValue(1)).
		WithField("fn", fnValue(echoFn())).
		WithField("detail", obj(prop("a", hostfunc.HostValue{Kind: hostfunc.HostDate, NumVal: 0}))).
		WithField("when", hostfunc.HostValue{Kind: hostfunc.HostDate, NumVal: 86_400_000})
}

// fixtureThrown is what host.fail(name) throws. "kind:<k>" is a failure of
// kind k, so a case can name each of the language's own kinds.
func fixtureThrown(name string) hostfunc.HostValue {
	if k, ok := strings.CutPrefix(name, "kind:"); ok {
		return failure(hostfunc.NewFailure(k, "failure of kind "+k))
	}
	switch name {
	case "error":
		return errValue(richError())
	case "located":
		return located(hostfunc.NamedHostError("RangeError", "at the call").WithField("code", hostfunc.NumberValue(7)))
	case "located-custom":
		return located(hostfunc.NamedHostError("Oops", "custom name"))
	case "located-syntax":
		return located(hostfunc.NamedHostError("SyntaxError", "bad syntax"))
	case "failure":
		return failure(hostfunc.NewFailure("Quota", "over quota").WithSuggestions("wait", "pay"))
	case "failure-exec":
		return failure(hostfunc.NewFailure("ExecutionFailure", "plain failure"))
	case "failure-type":
		return failure(hostfunc.NewFailure("InvalidDataValue", "bad data"))
	case "string":
		return hostfunc.StringValue("boom")
	case "number":
		return hostfunc.NumberValue(4)
	case "object":
		return obj(prop("why", hostfunc.StringValue("because")))
	case "marker":
		return hostfunc.HostValue{Kind: hostfunc.HostFunctionMarker}
	case "bad-url":
		return hostfunc.HostValue{Kind: hostfunc.HostURL, URLVal: "not a url"}
	case "undefined":
		return hostfunc.UndefinedValue()
	}
	return errValue(hostfunc.NewHostError("unknown " + name))
}

// show renders a host value exactly, so a case sees what crossed: its kind,
// and each part of it.
func show(h *hostfunc.HostValue) string {
	switch h.Kind {
	case hostfunc.HostUndefined:
		return "undefined"
	case hostfunc.HostNull:
		return "null"
	case hostfunc.HostBool:
		return strconv.FormatBool(h.BoolVal)
	case hostfunc.HostNumber:
		return num(h.NumVal)
	case hostfunc.HostKindString:
		return quote(h.StrVal)
	case hostfunc.HostArray:
		parts := make([]string, len(h.ArrayVal))
		for i, item := range h.ArrayVal {
			if item == nil {
				parts[i] = "<hole>"
			} else {
				parts[i] = show(item)
			}
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case hostfunc.HostObject:
		return "{" + fieldsText(h.ObjectVal) + "}"
	case hostfunc.HostMap:
		parts := make([]string, len(h.MapVal))
		for i := range h.MapVal {
			parts[i] = show(&h.MapVal[i].Key) + " => " + show(&h.MapVal[i].Value)
		}
		return "Map{" + strings.Join(parts, ", ") + "}"
	case hostfunc.HostSet:
		parts := make([]string, len(h.SetVal))
		for i := range h.SetVal {
			parts[i] = show(&h.SetVal[i])
		}
		return "Set{" + strings.Join(parts, ", ") + "}"
	case hostfunc.HostKindFunction:
		return "Function(" + quote(hostfunc.NewHostString(h.FuncVal.Name())) + ")"
	case hostfunc.HostKindError:
		return "Error" + errorText(h.ErrVal)
	case hostfunc.HostKindLocated:
		return "Located" + errorText(h.ErrVal)
	case hostfunc.HostKindFailure:
		f := h.FailureVal
		s := make([]string, len(f.Suggestions))
		for i, x := range f.Suggestions {
			s[i] = quote(x)
		}
		return "Failure(" + quote(hostfunc.NewHostString(f.Kind)) + ", " + quote(f.Message) + ", [" + strings.Join(s, ", ") + "])"
	case hostfunc.HostDate:
		return "Date(" + num(h.NumVal) + ")"
	case hostfunc.HostRegExp:
		return "RegExp(" + quote(h.StrVal) + ", " + quote(hostfunc.NewHostString(h.RegExpFlags)) + ")"
	case hostfunc.HostURL:
		return "Url(" + quote(hostfunc.NewHostString(h.URLVal)) + ")"
	case hostfunc.HostSearchParams:
		return "SearchParams" + pairsText(h.PairsVal)
	case hostfunc.HostHeaders:
		return "Headers" + pairsText(h.PairsVal)
	case hostfunc.HostBytes:
		return "Bytes" + bytesText(h.BytesVal)
	case hostfunc.HostBuffer:
		return "Buffer" + bytesText(h.BytesVal)
	case hostfunc.HostKindTypedArray:
		vals := h.TypedVal.Values()
		parts := make([]string, len(vals))
		for i, x := range vals {
			parts[i] = num(x)
		}
		return h.TypedVal.Kind().Name() + "[" + strings.Join(parts, ", ") + "]"
	case hostfunc.HostFunctionMarker:
		return "FunctionMarker"
	}
	return "Other"
}

// fieldsText renders properties as "key": value.
func fieldsText(props []hostfunc.HostProperty) string {
	parts := make([]string, len(props))
	for i := range props {
		parts[i] = quote(props[i].Key) + ": " + show(&props[i].Value)
	}
	return strings.Join(parts, ", ")
}

// errorText renders an error's name, message, cause and fields.
func errorText(e *hostfunc.HostError) string {
	cause := "none"
	if e.Cause != nil {
		cause = show(e.Cause)
	}
	return "(" + quote(e.Name) + ", " + quote(e.Message) + ", cause " + cause + ", {" + fieldsText(e.Fields) + "})"
}

// pairsText renders name-value pairs.
func pairsText(list []hostfunc.NameValue) string {
	parts := make([]string, len(list))
	for i, p := range list {
		parts[i] = quote(hostfunc.NewHostString(p.Name)) + ": " + quote(hostfunc.NewHostString(p.Value))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// bytesText renders bytes as their numbers.
func bytesText(b []byte) string {
	parts := make([]string, len(b))
	for i, x := range b {
		parts[i] = strconv.Itoa(int(x))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// num renders a number as the shortest decimal that reads back as it,
// without an exponent, as Rust's Display does.
func num(x float64) string {
	switch {
	case math.IsNaN(x):
		return "NaN"
	case math.IsInf(x, 1):
		return "Infinity"
	case math.IsInf(x, -1):
		return "-Infinity"
	}
	return strconv.FormatFloat(x, 'f', -1, 64)
}

// quote renders text in double quotes by its UTF-16 code units: printable
// ASCII as itself but for '"' and '\', and any other unit as \uXXXX, so lone
// surrogates show.
func quote(s hostfunc.HostString) string {
	// Quote each code unit.
	var b strings.Builder
	b.WriteByte('"')
	for _, u := range s.ToUTF16() {
		switch {
		case u == 0x22:
			b.WriteString(`\"`)
		case u == 0x5c:
			b.WriteString(`\\`)
		case u >= 0x20 && u <= 0x7e:
			b.WriteByte(byte(u))
		default:
			h := strconv.FormatUint(uint64(u), 16)
			b.WriteString(`\u` + strings.Repeat("0", 4-len(h)) + h)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// stallTask is host work that never completes: every poll finds it pending
// and it never wakes the run, so only the run's timeout ends a wait on it.
type stallTask struct{}

// Poll reports the work still pending.
func (stallTask) Poll(func()) (hostfunc.HostResult, bool) { return hostfunc.HostResult{}, false }
