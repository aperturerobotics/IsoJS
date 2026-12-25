package engine_test

import (
	"io"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// arrayLikeCases run Array.prototype methods on receivers that are not
// arrays, checked against what a standard JavaScript engine gives.
var arrayLikeCases = []struct{ name, src, want string }{
	{"arguments", `
		const A = Array.prototype;
		function f() { return [A.slice.call(arguments, 1).join('/'), A.join.call(arguments, '-'), A.map.call(arguments, x => x * 2).join('/'), A.indexOf.call(arguments, 3)] }
		f(1, 2, 3).join()`, "2/3,1-2-3,2/4/6,2"},
	{"holes and order", `
		const A = Array.prototype, o = { length: 4, 1: 'b', 3: 'd' }, seen = [];
		A.forEach.call(o, (x, i, all) => seen.push(i + x + (all === o)));
		const m = A.map.call(o, x => x + x);
		[seen.join('/'), 0 in m, m.length, m[3], A.reduce.call(o, (a, b) => a + b), A.reduceRight.call(o, (a, b) => a + b),
			A.findIndex.call(o, x => x === undefined), A.includes.call(o, undefined), A.indexOf.call(o, undefined), A.lastIndexOf.call(o, 'd', -1)].join()`,
		"1btrue/3dtrue,false,4,dd,bd,db,0,true,-1,3"},
	{"writes", `
		const A = Array.prototype, show = o => JSON.stringify(o), o = { length: 0 }, out = [];
		out.push(A.push.call(o, 3, 1, 2), show(o), A.unshift.call(o, 0), show(o), A.shift.call(o), A.pop.call(o), show(o));
		const s = { length: 4, 0: 'd', 2: 'a', 3: 'c' };
		out.push(show(A.sort.call(s)), show(A.reverse.call(s)), A.splice.call(s, 1, 2, 'x', 'y', 'z').join('/'), show(s));
		out.push(show(A.fill.call({ length: 3 }, 7, 1)), show(A.copyWithin.call({ length: 5, 3: 1 }, 0, 3)));
		out.join(' ')`,
		`3 {"0":3,"1":1,"2":2,"length":3} 4 {"0":0,"1":3,"2":1,"3":2,"length":4} 0 2 {"0":3,"1":1,"length":2} ` +
			`{"0":"a","1":"c","2":"d","length":4} {"1":"d","2":"c","3":"a","length":4} d/c {"1":"x","2":"y","3":"z","4":"a","length":5} ` +
			`{"1":7,"2":7,"length":3} {"0":1,"3":1,"length":5}`},
	{"strings, primitives and proxies", `
		const A = Array.prototype, err = f => { try { f(); return 'no error' } catch (e) { return e.name } };
		[A.map.call('a\u{1F600}', x => x.length).join('/'), A.join.call(5), A.slice.call(true).length, err(() => A.push.call('a', 1)), err(() => A.map.call(null, x => x)),
			A.filter.call(new Proxy([1, 2, 3], {}), x => x > 1).join('/'), A.concat.call({ length: 1 }, [2]).length, A.toSorted.call({ length: 2, 0: 2, 1: 1 }).join('/')].join()`,
		"1/1/1,,0,TypeError,TypeError,2/3,2,1/2"},
	{"subclass of Iterator", `
		class A extends Iterator { next() { return { done: this.n > 2, value: this.n++ } } n = 0 }
		const err = f => { try { f(); return 'no error' } catch (e) { return e.name } };
		[new A().map(x => x * 2).toArray().join('/'), new A() instanceof Iterator, err(() => new Iterator()), err(() => Iterator())].join()`,
		"0/2/4,true,TypeError,TypeError"},
	{"surrogate code points", `
		[String.fromCodePoint(0xd83d).charCodeAt(0), String.fromCodePoint(0xd83d, 0xde00) === '\u{1F600}'].join()`, "55357,true"},
	{"flatMap", `
		const F = Array.prototype.flatMap, err = f => { try { f(); return 'no error' } catch (e) { return e.name } };
		[F.call({ length: 4, 0: 1, 2: 3 }, (x, i) => [x, [i]]).length, F.call('ab', x => [x, x]).join('/'), F.call({ length: 1, 0: 1 }, function () { return this.k }, { k: 7 })[0],
			err(() => F.call({ length: 1 }, 1))].join()`, "4,a/a/b/b,7,TypeError"},
	{"strings are written only where a method writes", `
		const A = Array.prototype, err = f => { try { return String(f()) } catch (e) { return e.name } };
		[err(() => A.fill.call('abc', 1, 0, 0)), err(() => A.fill.call('abc', 1)), err(() => A.reverse.call('a')), err(() => A.reverse.call('ab')),
			err(() => A.copyWithin.call('abc', 0, 3)), err(() => A.copyWithin.call('abc', 0, 1)), err(() => A.sort.call('')), err(() => A.sort.call('a')),
			err(() => A.pop.call('')), err(() => A.shift.call('ab')), err(() => A.unshift.call('a')), err(() => A.splice.call('a', 0, 0))].join()`,
		"abc,TypeError,a,TypeError,abc,TypeError,,TypeError,TypeError,TypeError,TypeError,TypeError"},
	{"arguments outlive a length getter", `
		const f = (a, b, c, d, e, g) => { let x = a, y = b, z = c; return x + y + z + d + e + g };
		const o = { 0: 'a', 1: 'b', get length() { f(1, 2, 3, 4, 5, 6); return 2 }, indexOf: Array.prototype.indexOf, join: Array.prototype.join, includes: Array.prototype.includes };
		[o.indexOf('b', 0), o.join('-'), o.includes('b')].join()`, "1,a-b,true"},
}

// TestArrayLikes runs the cases, and again after a snapshot, whose natives
// must still take array-likes.
func TestArrayLikes(t *testing.T) {
	blob, err := extendedSession().SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range arrayLikeCases {
		t.Run(c.name, func(t *testing.T) {
			restored := extendedSession()
			if err := restored.RestoreSnapshot(blob); err != nil {
				t.Fatal(err)
			}
			for _, s := range []*engine.Session{extendedSession(), restored} {
				val, err := s.EvalProgram(c.src)
				if err != nil {
					t.Fatal(err)
				}
				if got := s.VM().Text(val.Str()); got != c.want {
					t.Fatalf("got  %s\nwant %s", got, c.want)
				}
			}
		})
	}
}

// TestArrayLikeStops checks that a walk over a huge array-like's absent
// elements, which calls no program code, still meets the step limit, and that
// a session without DefineGlobalThis refuses an array-like.
func TestArrayLikeStops(t *testing.T) {
	steps := uint64(1_000_000)
	s := engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout: io.Discard, DefineGlobalThis: true, Limits: vm.Limits{MaxSteps: &steps},
	})
	if _, err := s.EvalProgram(`Array.prototype.indexOf.call({ length: 2 ** 53 }, 1)`); err == nil {
		t.Fatal("the walk ran to its end")
	}
	plain := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard})
	if _, err := plain.EvalProgram(`Array.prototype.indexOf.call({ length: 1 }, 1)`); err == nil {
		t.Fatal("a default session took an array-like")
	}
}

// TestArrayLikeStringTables checks that a method makes no string per unit of
// a string it does not read, and no name per absent index it deletes.
func TestArrayLikeStringTables(t *testing.T) {
	for _, src := range []string{
		`Array.prototype.at.call('\u00e9'.repeat(100000), 0)`,
		`try { Array.prototype.pop.call('\u00e9'.repeat(100000)) } catch {}`,
		`Array.prototype.shift.call({ length: 100000 })`,
		`Array.prototype.splice.call({ length: 100000 }, 0, 50000)`,
		`Array.prototype.copyWithin.call({ length: 100000 }, 0, 50000)`,
	} {
		s := extendedSession()
		if _, err := s.EvalProgram(`0`); err != nil {
			t.Fatal(err)
		}
		strs, atoms := s.VM().Atoms.Len(), len(s.VM().Atoms.AtomStrs)
		if _, err := s.EvalProgram(src); err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if d, a := s.VM().Atoms.Len()-strs, len(s.VM().Atoms.AtomStrs)-atoms; d > 1000 || a > 1000 {
			t.Errorf("%s made %d strings and %d names", src, d, a)
		}
	}
}

// TestArrayLikeSteps checks that each pass a method makes over its receiver
// spends a step per index.
func TestArrayLikeSteps(t *testing.T) {
	const n = 100_000
	for src, passes := range map[string]uint64{
		`Array.prototype.splice.call({ length: 100000 }, 0, 100000)`: 2,
		`Array.prototype.sort.call(new Uint8Array(100000))`:          2,
	} {
		limit := uint64(1 << 40)
		s := engine.NewSessionWithConfig(engine.SessionConfig{
			Stdout: io.Discard, DefineGlobalThis: true, Limits: vm.Limits{MaxSteps: &limit},
		})
		if _, err := s.EvalProgram(src); err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := s.VM().Host.Meter.Steps; got < passes*n*9/10 {
			t.Errorf("%s spent %d steps, want about %d", src, got, passes*n)
		}
	}
}

// TestArrayLikeHeldValues checks that a heap measure in program code a method
// calls counts what the method has only in Go locals: each case fits the
// limit but for one such value.
func TestArrayLikeHeldValues(t *testing.T) {
	const prelude = `
		const big = () => new Array(700000).fill(0), work = () => { for (let i = 0; i < 4; i++) big() }, A = Array.prototype;
		const lone = { get length() { return 1 }, set length(n) { work() } };
		const pair = new Proxy({ length: 2, 0: 1, 1: 1 }, { get: (t, k) => k === '0' ? big() : t[k], set: () => { work(); return true } });`
	for _, c := range []struct {
		name, src string
		over      bool
	}{
		{"control", `work(); lone[0] = big(); delete lone[0]; lone.length = 0`, false},
		{"control with a trap", `A.forEach.call(pair, () => {}); pair[1] = 1`, false},
		{"pop", `lone[0] = big(); A.pop.call(lone)`, true},
		{"shift", `lone[0] = big(); A.shift.call(lone)`, true},
		{"reverse", `A.reverse.call(pair)`, true},
		{"toSorted", `A.toSorted.call(pair, () => { work(); return 0 })`, true},
		{"flatMap", `A.flatMap.call({ length: 2, 0: 1, 1: 2 }, (x, i) => i ? work() : big())`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			heap := uint64(18 << 20)
			s := engine.NewSessionWithConfig(engine.SessionConfig{
				Stdout: io.Discard, DefineGlobalThis: true, Limits: vm.Limits{MaxHeapBytes: &heap, Collect: true},
			})
			_, err := s.EvalProgram(prelude + c.src)
			if over := s.VM().Fatal != nil; over != c.over || !over && err != nil {
				t.Fatalf("over the limit = %v (%v), want %v", over, err, c.over)
			}
		})
	}
}
