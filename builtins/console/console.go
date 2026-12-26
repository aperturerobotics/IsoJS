package console

import (
	"strconv"
	"strings"
	"unicode/utf8"

	jsbytes "github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/builtins/date"
	mathnum "github.com/aperturerobotics/isojs/builtins/mathnum"
	"github.com/aperturerobotics/isojs/vm"
)

// Sink receives each line the console writes: prefix is "", "[debug] ",
// "[warn] " or "[error] ", and line is the whole line with the prefix and
// group indentation already applied.
type Sink func(prefix, line string)

// state is what count, group and time remember between calls, as
// psychoscript's ConsoleState. It lives in Go beside the VM and is not part
// of a VM snapshot.
type state struct {
	sink   Sink
	counts []labelNum
	// timers holds the epoch milliseconds each time label started at.
	timers []labelNum
	indent string
}

// labelNum is a count or a timer start under its label, kept in first-use
// order.
type labelNum struct {
	label string
	n     float64
}

// methods lists the console's methods in psychoscript's order, each a call
// on the console's state.
var methods = []struct {
	name string
	fn   func(*state, *vm.VM, []vm.Value) error
}{
	{"log", (*state).log},
	{"info", (*state).log},
	{"debug", (*state).debug},
	{"warn", (*state).warn},
	{"error", (*state).error},
	{"dir", (*state).dir},
	{"table", (*state).table},
	{"assert", (*state).assert},
	{"count", (*state).count},
	{"countReset", (*state).countReset},
	{"group", (*state).group},
	{"groupCollapsed", (*state).group},
	{"groupEnd", (*state).groupEnd},
	{"trace", (*state).trace},
	{"time", (*state).time},
	{"timeLog", (*state).timeLog},
	{"timeEnd", (*state).timeEnd},
}

// Setup installs the global console, writing its lines to sink. Every
// method is hidden with length 0, as psychoscript defines them.
func Setup(m *vm.VM, sink Sink) {
	// Define each method on a new object over one fresh state.
	s := &state{sink: sink}
	obj := m.NewObject()
	m.ReserveProps(obj, len(methods))
	for _, d := range methods {
		m.DefineHidden(obj, m.Atoms.Intern(d.name), m.NativeFunction(d.name, 0, hostFor(s, d.fn), vm.Undef()))
	}
	m.Global("console", vm.ObjVal(obj))
}

// Rebind gives the console Setup installed in m a fresh state writing to
// sink, as a new Setup would, for a VM cloned from one where Setup ran: the
// clone's console functions otherwise share the template's state. It finds
// each function on the global console object, so it must run before any
// script can replace one.
func Rebind(m *vm.VM, sink Sink) {
	// Point each method's host function at the new state.
	s := &state{sink: sink}
	obj := m.GetGlobal("console").Obj()
	for _, d := range methods {
		f := m.GetObj(obj, m.Atoms.Intern(d.name))
		m.Heap.OwnNative(f.Obj()).Host = hostFor(s, d.fn)
	}
}

// hostFor returns the host function that runs console method fn on s.
//
//go:noinline
func hostFor(s *state, fn func(*state, *vm.VM, []vm.Value) error) vm.HostFn {
	return func(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return vm.Undef(), fn(s, m, args)
	}
}

// push writes prefix and message as one line, each of the message's lines
// indented by the groups open, as message.replace(/^/gm, indent) would. The
// line leaves the VM as host text, each lone surrogate as U+FFFD.
func (s *state) push(prefix, message string) {
	// Without a group open the message is the line.
	message = vm.HostText(message)
	if s.indent == "" {
		s.sink(prefix, prefix+message)
		return
	}

	// Copy whole spans between line breaks and malformed bytes.
	var b strings.Builder
	b.Grow(len(prefix) + len(s.indent)*2 + len(message))
	b.WriteString(prefix)
	b.WriteString(s.indent)
	start := 0
	for i := 0; i < len(message); {
		c := message[i]
		if c < utf8.RuneSelf {
			i++
			if c == '\n' || c == '\r' {
				b.WriteString(message[start:i])
				b.WriteString(s.indent)
				start = i
			}
			continue
		}
		r, sz := utf8.DecodeRuneInString(message[i:])
		i += sz
		// Replace each malformed byte without rewriting valid spans.
		if r == utf8.RuneError && sz == 1 {
			b.WriteString(message[start : i-1])
			b.WriteRune(utf8.RuneError)
			start = i
			continue
		}
		if r == '\u2028' || r == '\u2029' {
			b.WriteString(message[start:i])
			b.WriteString(s.indent)
			start = i
		}
	}
	if start < len(message) {
		b.WriteString(message[start:])
	}
	s.sink(prefix, b.String())
}

// limited counts the UTF-16 units of the parts of one message toward the
// string limit as they are made.
type limited int

// format is v as console.log shows it, counted toward the limit.
func (l *limited) format(m *vm.VM, v vm.Value) (string, error) {
	text, err := FormatBounded(m, v)
	if err != nil {
		return "", err
	}
	return text, l.add(m, vm.UnitLen(text))
}

// add counts n more units, refusing past the limit.
func (l *limited) add(m *vm.VM, n int) error {
	*l += limited(n)
	return checkLength(m, int(*l))
}

// checkLength throws psychoscript's RangeError when n passes the limit.
func checkLength(m *vm.VM, n int) error {
	if n > maxStringLen {
		return m.ThrowRangeError("Invalid string length")
	}
	return nil
}

// formatArgs is the values as console.log shows them, joined by spaces.
func formatArgs(m *vm.VM, args []vm.Value) (string, error) {
	// Skip the builder when there is nothing to join.
	switch len(args) {
	case 0:
		return "", nil
	case 1:
		return FormatBounded(m, args[0])
	}

	// Join arguments as we format them.
	var l limited
	var b strings.Builder
	b.Grow(len(args) * 8)
	for i, a := range args {
		text, err := l.format(m, a)
		if err != nil {
			return "", err
		}
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(text)
	}
	return b.String(), nil
}

// line logs the formatted args under prefix.
func (s *state) line(m *vm.VM, prefix string, args []vm.Value) error {
	message, err := formatArgs(m, args)
	if err != nil {
		return err
	}
	s.push(prefix, message)
	return nil
}

// log is console.log and console.info.
func (s *state) log(m *vm.VM, args []vm.Value) error { return s.line(m, "", args) }

// debug is console.debug.
func (s *state) debug(m *vm.VM, args []vm.Value) error { return s.line(m, "[debug] ", args) }

// warn is console.warn.
func (s *state) warn(m *vm.VM, args []vm.Value) error { return s.line(m, "[warn] ", args) }

// error is console.error.
func (s *state) error(m *vm.VM, args []vm.Value) error { return s.line(m, "[error] ", args) }

// dir is console.dir: only the first argument, or undefined.
func (s *state) dir(m *vm.VM, args []vm.Value) error {
	if len(args) == 0 {
		s.push("", "undefined")
		return nil
	}
	return s.line(m, "", args[:1])
}

// label is a count's or timer's label: "default" when omitted.
func label(m *vm.VM, args []vm.Value) (string, error) {
	v := vm.Arg(args, 0)
	if v.Kind == vm.KindUndef {
		return "default", nil
	}
	return jsbytes.BuiltinString(m, v)
}

// assert is console.assert: an error line when the first argument is falsy.
func (s *state) assert(m *vm.VM, args []vm.Value) error {
	// A truthy condition logs nothing; with no message the line is bare.
	if m.Truthy(vm.Arg(args, 0)) {
		return nil
	}
	if len(args) < 2 {
		s.push("[error] ", "Assertion failed")
		return nil
	}

	// The message follows a colon when it starts with a string.
	rest := args[1:]
	sep := " "
	if rest[0].Kind == vm.KindStr {
		sep = ": "
	}
	message, err := formatArgs(m, rest)
	if err != nil {
		return err
	}
	s.push("[error] ", "Assertion failed"+sep+message)
	return nil
}

// find returns the entry under label in list, or nil.
func find(list []labelNum, label string) *labelNum {
	for i := range list {
		if list[i].label == label {
			return &list[i]
		}
	}
	return nil
}

// count is console.count.
func (s *state) count(m *vm.VM, args []vm.Value) error {
	// Bump the label's count, starting it at 1, and log it.
	name, err := label(m, args)
	if err != nil {
		return err
	}
	n := 1.0
	if c := find(s.counts, name); c != nil {
		c.n++
		n = c.n
	} else {
		s.counts = append(s.counts, labelNum{name, 1})
	}
	s.push("", name+": "+vm.NumToString(n))
	return nil
}

// countReset is console.countReset.
func (s *state) countReset(m *vm.VM, args []vm.Value) error {
	// Zero a known label; an unknown one only warns.
	name, err := label(m, args)
	if err != nil {
		return err
	}
	c := find(s.counts, name)
	if c == nil {
		s.push("[warn] ", "Count for '"+name+"' does not exist")
		return nil
	}
	c.n = 0
	return nil
}

// group is console.group and console.groupCollapsed.
func (s *state) group(m *vm.VM, args []vm.Value) error {
	if len(args) > 0 {
		if err := s.line(m, "", args); err != nil {
			return err
		}
	}
	s.indent += "  "
	return nil
}

// groupEnd is console.groupEnd.
func (s *state) groupEnd(*vm.VM, []vm.Value) error {
	s.indent = s.indent[min(2, len(s.indent)):]
	return nil
}

// trace is console.trace, which has no stack to show.
func (s *state) trace(m *vm.VM, args []vm.Value) error {
	// The line is Trace, then the message when there is one.
	if len(args) == 0 {
		s.push("[error] ", "Trace")
		return nil
	}
	message, err := formatArgs(m, args)
	if err != nil {
		return err
	}
	s.push("[error] ", "Trace: "+message)
	return nil
}

// time is console.time.
func (s *state) time(m *vm.VM, args []vm.Value) error {
	// Start the label's timer unless it is already running.
	name, err := label(m, args)
	if err != nil {
		return err
	}
	now, err := date.NowMS(m)
	if err != nil {
		return err
	}
	if find(s.timers, name) != nil {
		s.push("[warn] ", "Label '"+name+"' already exists for console.time()")
		return nil
	}
	s.timers = append(s.timers, labelNum{name, now})
	return nil
}

// elapsed is the time since the label's time as Node shows it, or "" after
// logging a warning when it has none. Timers read the run's clock, as
// psychoscript's console_elapsed does, so a fixture clock fixes them.
func (s *state) elapsed(m *vm.VM, name, method string) (string, error) {
	// Warn for a label never started, else show the time in ms or s.
	t := find(s.timers, name)
	if t == nil {
		s.push("[warn] ", "No such label '"+name+"' for console."+method+"()")
		return "", nil
	}
	now, err := date.NowMS(m)
	if err != nil {
		return "", err
	}
	ms := now - t.n
	if ms < 1000 {
		return mathnum.NumToFixed(ms, 3) + "ms", nil
	}
	return mathnum.NumToFixed(ms/1000, 3) + "s", nil
}

// timeLog is console.timeLog.
func (s *state) timeLog(m *vm.VM, args []vm.Value) error {
	// Find the label's elapsed time; an unknown label only warns.
	name, err := label(m, args)
	if err != nil {
		return err
	}
	t, err := s.elapsed(m, name, "timeLog")
	if err != nil || t == "" {
		return err
	}

	// Append each further argument as console.log shows it.
	var l limited
	message := name + ": " + t
	if err := l.add(m, vm.UnitLen(message)); err != nil {
		return err
	}
	for _, a := range args[min(1, len(args)):] {
		text, err := l.format(m, a)
		if err != nil {
			return err
		}
		message += " " + text
	}
	s.push("", message)
	return nil
}

// timeEnd is console.timeEnd.
func (s *state) timeEnd(m *vm.VM, args []vm.Value) error {
	// Find the label's elapsed time; an unknown label only warns.
	name, err := label(m, args)
	if err != nil {
		return err
	}
	t, err := s.elapsed(m, name, "timeEnd")
	if err != nil || t == "" {
		return err
	}

	// Drop the timer, then log its time.
	kept := s.timers[:0]
	for _, x := range s.timers {
		if x.label != name {
			kept = append(kept, x)
		}
	}
	s.timers = kept
	s.push("", name+": "+t)
	return nil
}

// isOpaque reports whether v is a reference rather than data: a function,
// promise, iterator or namespace, as psychoscript's is_opaque.
func isOpaque(m *vm.VM, v vm.Value) bool {
	if v.Kind != vm.KindObj {
		return false
	}
	switch m.Obj(v.Obj()).Kind {
	case vm.ObjOrdinary, vm.ObjHost, vm.ObjError, vm.ObjArguments, vm.ObjArray, vm.ObjMap, vm.ObjSet,
		vm.ObjWeakMap, vm.ObjWeakSet, vm.ObjWeakRef, vm.ObjFinalization, vm.ObjDate, vm.ObjBytes, vm.ObjDecoder, vm.ObjWrapper:
		return false
	}
	return true
}

// cell is one table cell under its column.
type cell struct {
	key string
	val vm.Value
}

// row is one table row under its index.
type row struct {
	index string
	cells []cell
}

// tableValues is a row's cells: an object's own entries, or the chosen
// columns, or for anything else the value itself under Value.
func tableValues(m *vm.VM, v vm.Value, columns []string, hasColumns bool) []cell {
	if v.Kind != vm.KindObj || m.Obj(v.Obj()).Kind == vm.ObjArray {
		return []cell{{"Value", v}}
	}
	if hasColumns {
		out := make([]cell, len(columns))
		for i, c := range columns {
			val, lbl := shownProperty(m, v.Obj(), m.Atoms.Intern(c))
			if lbl != "" {
				val = m.StrVal(lbl)
			}
			out[i] = cell{c, val}
		}
		return out
	}
	return entryCells(m, v.Obj())
}

// entryCells is id's shown entries as cells, a program accessor as its
// label's text.
func entryCells(m *vm.VM, id vm.ID) []cell {
	entries := shownEntries(m, id)
	out := make([]cell, len(entries))
	for i, e := range entries {
		val := e.val
		if e.label != "" {
			val = m.StrVal(e.label)
		}
		out[i] = cell{m.Atoms.Text(e.key), val}
	}
	return out
}

// recordKeys orders keys as an object's would be: array indexes ascending,
// then the rest as first seen, each once.
func recordKeys(keys []string) []string {
	// Split the distinct keys into indexes and the rest.
	type intKey struct {
		idx uint64
		key string
	}
	var ints []intKey
	var rest []string
	seen := map[string]bool{}
	for _, k := range keys {
		if seen[k] {
			continue
		}
		seen[k] = true
		if i, ok := indexOfKey(k); ok {
			ints = append(ints, intKey{i, k})
		} else {
			rest = append(rest, k)
		}
	}

	// Sort the indexes ascending; they are distinct.
	for i := 1; i < len(ints); i++ {
		for j := i; j > 0 && ints[j].idx < ints[j-1].idx; j-- {
			ints[j], ints[j-1] = ints[j-1], ints[j]
		}
	}

	// The indexes come first.
	out := make([]string, 0, len(ints)+len(rest))
	for _, k := range ints {
		out = append(out, k.key)
	}
	return append(out, rest...)
}

// indexOfKey parses an array index key: a canonical decimal below 2^32-1.
func indexOfKey(k string) (uint64, bool) {
	if k == "" || (len(k) > 1 && k[0] == '0') {
		return 0, false
	}
	n, err := strconv.ParseUint(k, 10, 64)
	if err != nil || n >= 1<<32-1 {
		return 0, false
	}
	return n, true
}

// tableSize refuses a table whose cells, each at least a tab, would pass
// the string limit, before they are made.
func tableSize(m *vm.VM, rows int, columns []string, hasColumns bool) error {
	if !hasColumns {
		return nil
	}
	return checkLength(m, rows*len(columns))
}

// tableColumns is console.table's column list: each item of an array
// second argument as text, or false when there is none.
func tableColumns(m *vm.VM, v vm.Value) ([]string, bool, error) {
	// Only an array chooses columns; a hole is undefined.
	if v.Kind != vm.KindObj || m.Obj(v.Obj()).Kind != vm.ObjArray {
		return nil, false, nil
	}
	items := append([]vm.Value(nil), m.Obj(v.Obj()).Items...)
	cols := make([]string, len(items))
	for i, it := range items {
		if it.Kind == vm.KindUninit {
			it = vm.Undef()
		}
		s, err := jsbytes.BuiltinString(m, it)
		if err != nil {
			return nil, false, err
		}
		cols[i] = s
	}
	return cols, true, nil
}

// tableRows is the rows of data: an array's items by index, an object's
// shown entries by key, or a primitive as row 0.
func tableRows(m *vm.VM, data vm.Value, columns []string, hasColumns bool) ([]row, error) {
	// A primitive is one row holding itself.
	if data.Kind != vm.KindObj {
		if err := tableSize(m, 1, columns, hasColumns); err != nil {
			return nil, err
		}
		return []row{{"0", []cell{{"Value", data}}}}, nil
	}
	var items []cell
	if m.Obj(data.Obj()).Kind == vm.ObjArray {
		for i, it := range m.Obj(data.Obj()).Items {
			if it.Kind == vm.KindUninit {
				it = vm.Undef()
			}
			items = append(items, cell{strconv.Itoa(i), it})
		}
	} else {
		items = entryCells(m, data.Obj())
	}
	if err := tableSize(m, len(items), columns, hasColumns); err != nil {
		return nil, err
	}
	rows := make([]row, len(items))
	for i, it := range items {
		rows[i] = row{it.key, tableValues(m, it.val, columns, hasColumns)}
	}
	return rows, nil
}

// table is console.table: tab-separated rows under an (index) header.
func (s *state) table(m *vm.VM, args []vm.Value) error {
	// Show undefined and an opaque value as console.log does.
	data := vm.Arg(args, 0)
	if data.Kind == vm.KindUndef {
		s.push("", "undefined")
		return nil
	}
	if isOpaque(m, data) {
		return s.line(m, "", []vm.Value{data})
	}
	columns, hasColumns, err := tableColumns(m, vm.Arg(args, 1))
	if err != nil {
		return err
	}
	rows, err := tableRows(m, data, columns, hasColumns)
	if err != nil {
		return err
	}

	// Each row's cells read like an object record: later duplicates win and
	// indexes sort first.
	for ri := range rows {
		cells := rows[ri].cells
		names := make([]string, len(cells))
		for i, c := range cells {
			names[i] = c.key
		}
		keys := recordKeys(names)
		merged := make([]cell, len(keys))
		for i, k := range keys {
			merged[i] = cell{k, vm.Undef()}
			for j := len(cells) - 1; j >= 0; j-- {
				if cells[j].key == k {
					merged[i].val = cells[j].val
					break
				}
			}
		}
		rows[ri].cells = merged
	}

	// The columns are the chosen ones, or every cell key in first-seen order.
	keys := columns
	if !hasColumns {
		seen := map[string]bool{}
		for _, r := range rows {
			for _, c := range r.cells {
				if !seen[c.key] {
					seen[c.key] = true
					keys = append(keys, c.key)
				}
			}
		}
	}
	if err := checkLength(m, len(rows)*len(keys)); err != nil {
		return err
	}

	// Lay out the header and one line per row.
	var l limited
	lines := []string{strings.Join(append([]string{"(index)"}, keys...), "\t")}
	for _, r := range rows {
		line := []string{r.index}
		for _, k := range keys {
			text, err := cellText(m, r.cells, k)
			if err != nil {
				return err
			}
			if err := l.add(m, vm.UnitLen(text)); err != nil {
				return err
			}
			line = append(line, text)
		}
		lines = append(lines, strings.Join(line, "\t"))
	}
	s.push("", strings.Join(lines, "\n"))
	return nil
}

// cellText is the text of the cell under key: empty when absent or
// undefined, a string as itself, anything else as console.log shows it.
func cellText(m *vm.VM, cells []cell, key string) (string, error) {
	for _, c := range cells {
		if c.key != key {
			continue
		}
		switch c.val.Kind {
		case vm.KindUndef:
			return "", nil
		case vm.KindStr:
			return m.Text(c.val.Str()), nil
		}
		return FormatBounded(m, c.val)
	}
	return "", nil
}
