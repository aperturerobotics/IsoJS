package std

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync"

	"github.com/aperturerobotics/isojs/core"
)

var _ core.Extension = (*Std)(nil)

// BootStatement is the statement a program starts with to install standard library globals
// when the embedder does not use the runtime's cached boot modules.
const BootStatement = "__std_boot();"

// librarySource is the JavaScript half of the standard library compiled once per process.
const librarySource = "({ __std_ready: true });"

var (
	libraryOnce   sync.Once
	libraryCached core.CompiledModule
	libraryErr    string
)

func libraryModule() (core.CompiledModule, error) {
	// Compile the shared JavaScript library module once per process.
	libraryOnce.Do(func() {
		libraryCached, libraryErr = compileLibraryModule(core.NewRuntime())
	})
	if libraryErr != "" {
		return core.CompiledModule{}, &StdError{Kind: ErrSource, Message: libraryErr}
	}
	return libraryCached, nil
}

// compileLibraryModule compiles the library module with rt, returning the diagnostic's
// message instead when it fails to compile.
func compileLibraryModule(rt *core.RuntimeBuilder) (core.CompiledModule, string) {
	mod, diag := rt.CompileModule(librarySource, "std:library")
	if diag != nil {
		return core.CompiledModule{}, diag.MessageLossy()
	}
	return mod, ""
}

// Host holds the machine capabilities injected by the embedder's composition root.
type Host struct {
	// Env holds the machine's environment variables.
	Env map[string]string
	// Clock supplies wall-clock timestamps and sleep operations.
	Clock Clock
	// Secrets stores secret values behind opaque handles.
	Secrets Secrets
	// Cwd is the base directory for relative fs and process.exec paths.
	Cwd string
	// UserAgent is the default User-Agent header for requests that do not set one.
	UserAgent string
	// FsScope restricts paths accessible to fs and process.exec.
	FsScope FsScope
	// HttpScope restricts hosts accessible to fetch.
	HttpScope HttpScope
}

// DefaultHost returns a Host rooted at "." with an empty environment, system clock,
// in-memory secrets, and unrestricted scopes.
func DefaultHost() Host {
	return Host{
		Env:       make(map[string]string),
		Clock:     SystemClock(),
		Secrets:   NewMemorySecrets(),
		Cwd:       ".",
		UserAgent: "",
		FsScope:   UnrestrictedFs(),
		HttpScope: UnrestrictedHttp(),
	}
}

// NewHost returns a Host at cwd with default environment, clock, secrets, and unrestricted scopes.
func NewHost(cwd string) Host {
	h := DefaultHost()
	if cwd != "" {
		h.Cwd = cwd
	}
	return h
}

// WithEnv returns a copy of Host with a defensive copy of env.
func (h Host) WithEnv(env map[string]string) Host {
	// Clone env so external mutations cannot affect the configured Host.
	cloned := make(map[string]string, len(env))
	maps.Copy(cloned, env)
	h.Env = cloned
	return h
}

// WithClock returns a copy of Host using clock.
func (h Host) WithClock(clock Clock) Host {
	h.Clock = clock
	return h
}

// WithSecrets returns a copy of Host using secrets.
func (h Host) WithSecrets(secrets Secrets) Host {
	if secrets != nil {
		h.Secrets = secrets
	}
	return h
}

// WithUserAgent returns a copy of Host with the given default User-Agent string.
func (h Host) WithUserAgent(userAgent string) Host {
	h.UserAgent = userAgent
	return h
}

// WithFsScope returns a copy of Host with the given filesystem scope.
func (h Host) WithFsScope(fsScope FsScope) Host {
	h.FsScope = fsScope
	return h
}

// WithHttpScope returns a copy of Host with the given HTTP scope.
func (h Host) WithHttpScope(httpScope HttpScope) Host {
	h.HttpScope = httpScope
	return h
}

// Part identifies one optional capability group of the standard library.
type Part uint8

const (
	PartFetch Part = iota
	PartCrypto
	PartEnv
	PartFs
	PartProcess
	PartTime
	PartCompression
	partCount
)

// AllParts lists every standard library Part in canonical order.
var AllParts = [partCount]Part{
	PartFetch,
	PartCrypto,
	PartEnv,
	PartFs,
	PartProcess,
	PartTime,
	PartCompression,
}

// String returns the canonical name of the Part.
func (p Part) String() string {
	switch p {
	case PartFetch:
		return "fetch"
	case PartCrypto:
		return "crypto"
	case PartEnv:
		return "env"
	case PartFs:
		return "fs"
	case PartProcess:
		return "process"
	case PartTime:
		return "time"
	case PartCompression:
		return "compression"
	default:
		return ""
	}
}

// ModuleAlias returns the module specifier and backing global name for the Part.
func (p Part) ModuleAlias() (specifier string, global string) {
	switch p {
	case PartFetch:
		return "std:fetch", "fetch"
	case PartCrypto:
		return "std:crypto", "crypto"
	case PartEnv:
		return "std:env", "env"
	case PartFs:
		return "std:fs", "fs"
	case PartProcess:
		return "std:process", "process"
	case PartTime:
		return "std:time", "time"
	case PartCompression:
		return "std:zip", "zip"
	default:
		return "", ""
	}
}

// StdErrorKind categorizes standard library initialization errors.
type StdErrorKind uint8

const (
	// ErrSource indicates the library's embedded JavaScript failed to compile.
	ErrSource StdErrorKind = iota
)

// StdError describes a failure setting up the standard library.
type StdError struct {
	Kind    StdErrorKind
	Message string
}

// Error implements the error interface.
func (e *StdError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("the standard library's JavaScript doesn't compile: %s", e.Message)
}

// Std is a configured standard library instance ready to attach to a Runtime as a core.Extension.
type Std struct {
	host        Host
	parts       []Part
	client      *http.Client
	partsModule core.CompiledModule
	module      core.CompiledModule
	scope       string
}

// NewStd builds the complete standard library with all Parts enabled.
func NewStd(host Host) (*Std, error) {
	return WithParts(host, AllParts[:])
}

// WithParts builds the standard library with only the requested Parts enabled.
// Parts are deduplicated and ordered canonically so equivalent selections produce identical scope IDs.
func WithParts(host Host, parts []Part) (*Std, error) {
	// Mark requested parts in a fixed-size table to deduplicate in O(n) and preserve AllParts order.
	var selected [partCount]bool
	for _, p := range parts {
		if p < partCount {
			selected[p] = true
		}
	}
	ordered := make([]Part, 0, partCount)
	partNames := make([]string, 0, partCount)
	for _, p := range AllParts {
		if selected[p] {
			ordered = append(ordered, p)
			partNames = append(partNames, p.String())
		}
	}

	module, err := libraryModule()
	if err != nil {
		return nil, err
	}

	partsSource := formatPartsSource(partNames)
	partsModule, diag := core.NewRuntime().CompileModule(partsSource, "std:parts")
	if diag != nil {
		return nil, &StdError{Kind: ErrSource, Message: diag.MessageLossy()}
	}

	// Fill in defaults for a Host built as a zero value rather than with DefaultHost.
	if host.Cwd == "" {
		host.Cwd = "."
	}
	if host.Env == nil {
		host.Env = make(map[string]string)
	}
	if host.Secrets == nil {
		host.Secrets = NewMemorySecrets()
	}
	if host.Clock.kind == ClockSystem && host.Clock.system == nil {
		host.Clock = SystemClock()
	}
	envKeys := make([]string, 0, len(host.Env))
	for k := range host.Env {
		envKeys = append(envKeys, k)
	}
	scope := ScopeDigest(partNames, host.FsScope, host.HttpScope, envKeys, host.Cwd)
	client := NewHTTPClient(host.Env, host.HttpScope)

	return &Std{
		host:        host,
		parts:       ordered,
		client:      client,
		partsModule: partsModule,
		module:      module,
		scope:       scope,
	}, nil
}

// formatPartsSource builds the std:parts module source binding __std_parts to a JSON array of part names.
func formatPartsSource(partNames []string) string {
	// Emit a JS object literal with the canonical part names as a JSON string array.
	var b strings.Builder
	b.WriteString("({ __std_parts: [")
	for i, name := range partNames {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('"')
		b.WriteString(name)
		b.WriteByte('"')
	}
	b.WriteString("] });")
	return b.String()
}

// WithoutParts builds the standard library with every Part except those listed in omit.
func WithoutParts(host Host, omit []Part) (*Std, error) {
	// Build a fixed-size exclusion set in O(n) and keep all remaining canonical parts.
	var omitted [partCount]bool
	for _, p := range omit {
		if p < partCount {
			omitted[p] = true
		}
	}
	kept := make([]Part, 0, partCount)
	for _, p := range AllParts {
		if !omitted[p] {
			kept = append(kept, p)
		}
	}
	return WithParts(host, kept)
}

// ClockProvider returns the Host's Clock so Date.now and std time stay synchronized.
func (s *Std) ClockProvider() Clock {
	return s.host.Clock
}

// Host returns a pointer to the Host configuration backing this Std instance.
func (s *Std) Host() *Host {
	return &s.host
}

// Parts returns the canonically ordered slice of enabled Parts.
func (s *Std) Parts() []Part {
	out := make([]Part, len(s.parts))
	copy(out, s.parts)
	return out
}

// Globals returns the per-run globals ("__std" and "__std_boot") for embedders not using cached boot modules.
func (s *Std) Globals() []core.NamedGlobal {
	// Capture the compiled library module so __std_boot installs its exported globals on demand.
	mod := s.module
	boot := core.DirectFunctionValue(func(ctx core.EvalContext, _ []core.HostValue) (core.HostValue, error) {
		// Evaluate the cached module and install each exported key as a VM global.
		exports, err := ctx.EvalCompiled(mod)
		if err != nil {
			return core.Undefined(), err
		}
		for _, name := range ctx.Keys(exports) {
			val, getErr := ctx.Get(exports, name)
			if getErr != nil {
				return core.Undefined(), getErr
			}
			if setErr := ctx.SetGlobal(name, val); setErr != nil {
				return core.Undefined(), setErr
			}
		}
		return core.Undefined(), nil
	})
	return []core.NamedGlobal{
		{Name: "__std", Value: s.nativeNamespace()},
		{Name: "__std_boot", Value: boot},
	}
}

// ExtensionGlobals implements core.Extension, returning "__std" alone because boot modules install the rest.
func (s *Std) ExtensionGlobals(_ *core.Run) []core.NamedGlobal {
	return []core.NamedGlobal{
		{Name: "__std", Value: s.nativeNamespace()},
	}
}

// Modules implements core.Extension, returning the module specifier aliases for all enabled Parts.
func (s *Std) Modules() []core.ModuleAlias {
	aliases := make([]core.ModuleAlias, 0, len(s.parts))
	for _, p := range s.parts {
		specifier, global := p.ModuleAlias()
		aliases = append(aliases, core.ModuleAlias{
			Specifier: specifier,
			Global:    global,
		})
	}
	return aliases
}

// BootModules implements core.Extension, returning the parts manifest module followed by the library module.
func (s *Std) BootModules() []core.CompiledModule {
	return []core.CompiledModule{s.partsModule, s.module}
}

// ScopeID implements core.Extension, returning the deterministic capability scope digest.
func (s *Std) ScopeID() string {
	return s.scope
}

func (s *Std) nativeNamespace() core.HostValue {
	// Assemble the __std namespace with enabled parts and the always-present clock helper.
	partValues := make([]core.HostValue, len(s.parts))
	for i, p := range s.parts {
		partValues[i] = core.StringValue(p.String())
	}

	native := make([]core.HostField, 0, len(s.parts)+3)
	native = append(native, core.HostField{Key: "parts", Value: core.ArrayValue(partValues)})

	for _, p := range s.parts {
		switch p {
		case PartFetch:
			native = append(native, core.HostField{
				Key:   "fetch",
				Value: FetchNamespace(s.client, s.host.UserAgent, s.host.Secrets, s.host.HttpScope),
			})
		case PartCrypto:
			native = append(native, core.HostField{
				Key:   "crypto",
				Value: CryptoNamespace(s.host.Secrets),
			})
		case PartEnv:
			native = append(native, core.HostField{
				Key:   "env",
				Value: envNamespace(&s.host),
			})
		case PartFs:
			native = append(native, core.HostField{
				Key:   "fs",
				Value: FsNamespace(s.host.Cwd, s.host.Secrets, s.host.FsScope),
			})
		case PartProcess:
			native = append(native, core.HostField{
				Key:   "process",
				Value: ProcessNamespace(s.host.Cwd, s.host.Secrets, s.host.FsScope),
			})
		case PartTime:
			native = append(native, core.HostField{
				Key:   "time",
				Value: TimeNamespace(s.host.Clock),
			})
		case PartCompression:
			native = append(native, core.HostField{Key: "compress", Value: CompressNamespace()})
			native = append(native, core.HostField{Key: "zip", Value: ZipNamespace()})
		}
	}

	// Always expose clock so AbortSignal.timeout works even when PartTime is omitted.
	native = append(native, core.HostField{Key: "clock", Value: TimeNamespace(s.host.Clock)})
	return core.ObjectValue(native...)
}

func envNamespace(host *Host) core.HostValue {
	// Snapshot the environment map and secrets store for env.get lookups.
	variables := host.Env
	secrets := host.Secrets
	getFn := core.FunctionValue(func(args []core.HostValue, _ *core.CallContext) (core.HostValue, error) {
		// Look up the variable name and optionally seal it as a secret handle.
		name, _ := textFrom(argAt(args, 0))
		value, ok := variables[name]
		if !ok {
			return core.Undefined(), nil
		}
		if flagFrom(fieldOf(argAt(args, 1), "secret")) {
			buf := []byte(value)
			handle := secrets.Seal(buf)
			zeroBytes(buf)
			return core.StringValue(handle), nil
		}
		return core.StringValue(value), nil
	})
	return core.ObjectValue(core.HostField{Key: "get", Value: getFn})
}
