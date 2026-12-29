package web

import "github.com/aperturerobotics/isojs/vm"

// urlData is the payload of a URL object: the parsed URL and the
// URLSearchParams object linked to its query.
type urlData struct {
	// url is the parsed URL; a setter changes it in place.
	url *ParsedURL
	// params is the linked searchParams object, whose list mirrors the query.
	params vm.ID
}

// JSTag is the Object.prototype.toString tag of a URL.
func (*urlData) JSTag() string { return "URL" }

// JSText is a URL's href, as builtin_string gives it.
func (d *urlData) JSText(*vm.VM) string { return d.url.Href() }

// JSInspect is a URL's console form, its href.
func (d *urlData) JSInspect(*vm.VM) string { return d.url.Href() }

// urlFields are the URL accessors in psychoscript's URL_FIELDS order.
var urlFields = [...]string{
	"href", "origin", "protocol", "username", "password", "host", "hostname", "port", "pathname",
	"search", "hash",
}

// setupURL installs URL with its accessors, statics and methods.
func setupURL(m *vm.VM, p *protos) {
	// Define the constructor, an accessor for each field, the static methods and
	// the string methods.
	ctor := m.Ctor("URL", 1, func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return urlCtor(m, p, this, args)
	}, p.url, vm.Undef())
	for _, name := range urlFields {
		defineURLAccessor(m, p.url, name)
	}
	defineURLAccessor(m, p.url, "searchParams")
	defineMethods(m, ctor.Obj(), []methodSpec{
		{"canParse", 1, urlCanParse},
		{"parse", 1, func(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
			return urlParse(m, p, args)
		}},
	})
	defineMethods(m, p.url, []methodSpec{
		{"toString", 0, urlToString},
		{"toJSON", 0, urlToString},
	})
}

// defineURLAccessor defines field name on proto: a getter, and a setter for
// each field but origin and searchParams, which only have getters.
func defineURLAccessor(m *vm.VM, proto vm.ID, name string) {
	// Define the getter for the field, and a setter for each field that can be
	// written.
	key := m.Atoms.Intern(name)
	get := m.NativeFunction("get "+name, 0, func(m *vm.VM, this vm.Value, _ []vm.Value, callee vm.ID) (vm.Value, error) {
		d, ok := urlOf(m, this)
		if !ok {
			return vm.Undef(), m.AccessorIncompatible(callee, proto, name, this)
		}
		return urlGet(m, d, name), nil
	}, vm.Undef())
	set := vm.Undef()
	if name != "origin" && name != "searchParams" {
		set = m.NativeFunction("set "+name, 1, func(m *vm.VM, this vm.Value, args []vm.Value, callee vm.ID) (vm.Value, error) {
			d, ok := urlOf(m, this)
			if !ok {
				return vm.Undef(), m.AccessorIncompatible(callee, proto, name, this)
			}
			return vm.Undef(), urlSet(m, d, name, vm.Arg(args, 0))
		}, vm.Undef())
	}
	m.DefineAccessor(proto, key, get, set)
}

// urlOf returns v's URL payload when v is a URL.
func urlOf(m *vm.VM, v vm.Value) (*urlData, bool) {
	data, ok := m.HostData(v)
	if !ok {
		return nil, false
	}
	d, ok := data.(*urlData)
	return d, ok
}

// thisURL returns the payload of receiver this of URL.prototype.name.
func thisURL(m *vm.VM, this vm.Value, name string) (*urlData, error) {
	if d, ok := urlOf(m, this); ok {
		return d, nil
	}
	return nil, m.ThrowIncompatible("URL.prototype."+name, this)
}

// urlText is v's text as a URL argument: a URL's href, else its USVString.
func urlText(m *vm.VM, v vm.Value) (string, error) {
	if d, ok := urlOf(m, v); ok {
		return d.url.Href(), nil
	}
	return usvText(m, v)
}

// parseURLArgs parses args[0] against the optional base args[1]. It reports
// a parse failure as ok false and a thrown conversion as err.
func parseURLArgs(m *vm.VM, args []vm.Value) (u *ParsedURL, ok bool, err error) {
	// Convert the input, then any base.
	input, err := urlText(m, vm.Arg(args, 0))
	if err != nil {
		return nil, false, err
	}
	if vm.Arg(args, 1).Kind == vm.KindUndef {
		u, perr := ParseURL(input, "")
		return u, perr == nil, nil
	}
	baseText, err := urlText(m, vm.Arg(args, 1))
	if err != nil {
		return nil, false, err
	}

	// Parse the base on its own, then resolve the input against it.
	base, perr := ParseURL(baseText, "")
	if perr != nil {
		return nil, false, nil
	}
	u, perr = basicParse(input, base, nil, stateNone)
	return u, perr == nil, nil
}

// newURL allocates a URL over u with its linked searchParams object.
func newURL(m *vm.VM, p *protos, u *ParsedURL) vm.Value {
	// Build the search parameters over the URL's query, and link each object to
	// the other.
	pd := &paramsData{list: queryPairs(u), url: vm.NoID}
	params := m.NewHost(p.params, pd)
	id := m.NewHost(p.url, &urlData{url: u, params: params})
	pd.url = id
	return vm.ObjVal(id)
}

// urlCtor is new URL(input, base).
func urlCtor(m *vm.VM, p *protos, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Require new and an input.
	if err := requiresNew(m, this, "URL"); err != nil {
		return vm.Undef(), err
	}
	if len(args) == 0 {
		return vm.Undef(), m.ThrowTypeError("new URL(...) requires a URL string and an optional base URL.")
	}

	// Parse, naming the base in the failure when one was given.
	u, ok, err := parseURLArgs(m, args)
	if err != nil {
		return vm.Undef(), err
	}
	if ok {
		return newURL(m, p, u), nil
	}
	if vm.Arg(args, 1).Kind == vm.KindUndef {
		return vm.Undef(), m.ThrowTypeError("new URL(...) received an invalid URL.")
	}
	return vm.Undef(), m.ThrowTypeError("new URL(...) received an invalid URL or base URL.")
}

// urlCanParse is URL.canParse(input, base).
func urlCanParse(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	if len(args) == 0 {
		return vm.Undef(), m.ThrowTypeError("URL.canParse requires a URL argument.")
	}
	_, ok, err := parseURLArgs(m, args)
	return vm.BoolVal(ok), err
}

// urlParse is URL.parse(input, base): a URL, or null when parsing fails.
func urlParse(m *vm.VM, p *protos, args []vm.Value) (vm.Value, error) {
	if len(args) == 0 {
		return vm.Undef(), m.ThrowTypeError("URL.parse requires a URL argument.")
	}
	u, ok, err := parseURLArgs(m, args)
	if err != nil || !ok {
		return vm.NullVal(), err
	}
	return newURL(m, p, u), nil
}

// urlToString is URL.prototype.toString and toJSON: the href.
func urlToString(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	d, err := thisURL(m, this, "toString")
	if err != nil {
		return vm.Undef(), err
	}
	return jsText(m, d.url.Href()), nil
}

// urlGet reads field name of URL d.
func urlGet(m *vm.VM, d *urlData, name string) vm.Value {
	u := d.url
	var s string
	switch name {
	case "searchParams":
		return vm.ObjVal(d.params)
	case "href":
		s = u.Href()
	case "origin":
		s = u.Origin()
	case "protocol":
		s = u.Protocol()
	case "username":
		s = u.Username()
	case "password":
		s = u.Password()
	case "host":
		s = u.Host()
	case "hostname":
		s = u.Hostname()
	case "port":
		s = u.Port()
	case "pathname":
		s = u.Pathname()
	case "search":
		s = u.Search()
	default:
		s = u.Hash()
	}
	return jsText(m, s)
}

// urlSet writes field name of URL d from val as psychoscript's url_set
// does: an invalid href throws, any other invalid value is ignored, and the
// linked searchParams list is read again from the query.
func urlSet(m *vm.VM, d *urlData, name string, val vm.Value) error {
	// Convert the value, then apply it.
	text, err := usvText(m, val)
	if err != nil {
		return err
	}
	u := d.url
	switch name {
	case "href":
		next, perr := ParseURL(text, "")
		if perr != nil {
			return m.ThrowTypeError("URL.href received an invalid value.")
		}
		*u = *next
	case "protocol":
		u.setProtocol(text)
	case "username":
		u.setUsername(text)
	case "password":
		u.setPassword(text)
	case "host":
		u.setHost(text)
	case "hostname":
		u.setHostname(text)
	case "port":
		u.setPort(text)
	case "pathname":
		u.setPathname(text)
	case "search":
		u.setSearch(text)
	default:
		u.setHash(text)
	}

	// Mirror the query into the linked list.
	if pd, ok := paramsOf(m, vm.ObjVal(d.params)); ok {
		pd.list = queryPairs(u)
	}
	return nil
}

// TraceRefs passes the collector the URL's search params object.
func (d *urlData) TraceRefs(visit func(vm.Value)) {
	if d.params != vm.NoID {
		visit(vm.ObjVal(d.params))
	}
}

// JSHostSnapshot encodes the URL components and linked searchParams object id.
func (d *urlData) JSHostSnapshot() vm.HostSnapshot {
	u := d.url
	return vm.HostSnapshot{
		Kind:  "web.URL",
		Refs:  []vm.Id{d.params},
		Strs:  []string{u.scheme, u.username, u.password, u.host, u.port, u.path, u.query, u.fragment},
		Bools: []bool{u.hasHost, u.opaque, u.hasQuery, u.hasFragment, u.dotlessPath},
	}
}

// restoreURLSnapshot rebuilds a urlData payload from its validated HostSnapshot.
func restoreURLSnapshot(hs vm.HostSnapshot) (any, error) {
	if len(hs.Refs) != 1 || len(hs.Strs) != 8 || len(hs.Bools) != 5 {
		return nil, vm.ErrSnapshotCorrupt
	}
	return &urlData{
		url: &ParsedURL{
			scheme:      hs.Strs[0],
			username:    hs.Strs[1],
			password:    hs.Strs[2],
			host:        hs.Strs[3],
			port:        hs.Strs[4],
			path:        hs.Strs[5],
			query:       hs.Strs[6],
			fragment:    hs.Strs[7],
			hasHost:     hs.Bools[0],
			opaque:      hs.Bools[1],
			hasQuery:    hs.Bools[2],
			hasFragment: hs.Bools[3],
			dotlessPath: hs.Bools[4],
		},
		params: hs.Refs[0],
	}, nil
}

// _ is a type assertion.
var _ vm.HostSnapshotted = (*urlData)(nil)
