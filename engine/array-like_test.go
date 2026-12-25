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
