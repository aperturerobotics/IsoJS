package engine_test

import "testing"

// TestInheritedReadsFollowTheChain checks that one read site, warm on a member
// two prototypes up, sees every later edit of the chain: a value replaced or
// turned into an accessor on the holder, an override and its removal in
// between, an own property, and another class at the same site.
func TestInheritedReadsFollowTheChain(t *testing.T) {
	s := extendedSession()
	val, err := s.EvalProgram(`
		class A { f() { return 'A' } get g() { return 'ga' + this.id } }
		class B extends A { b() {} }
		class C extends B { c() {} }
		const o = new B(), out = []; o.id = 1;
		const f = x => x.f(), g = x => x.g;
		const read = () => { let r; for (let i = 0; i < 3; i++) r = f(o) + g(o); out.push(r) };
		read();
		A.prototype.f = () => 'A2'; read();
		B.prototype.f = () => 'B'; read();
		delete B.prototype.f; read();
		Object.defineProperty(B.prototype, 'g', { get() { return 'gb' }, configurable: true }); read();
		delete B.prototype.g; read();
		Object.defineProperty(A.prototype, 'f', { get() { return () => 'got' }, configurable: true }); read();
		Object.defineProperty(o, 'f', { value: () => 'own' }); read();
		out.join()`)
	if err != nil {
		t.Fatal(err)
	}
	const want = "Aga1,A2ga1,Bga1,A2ga1,A2gb,A2ga1,gotga1,ownga1"
	if got := s.VM().Text(val.Str()); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}

	// Other receivers at a warm site, and a chain of plain objects.
	val, err = s.EvalProgram(`
		class A { f() { return 'A' } }
		class B extends A { b() {} }
		class C extends B { c() {} }
		const out = [], f = x => x.f(), v = x => x.v;
		f(new B()); f(new B());
		out.push(f(new C()), f(new A()), f({ f: () => 'plain' }), f(new B()));
		delete A.prototype.f; try { f(new B()) } catch (e) { out.push(e.name) }
		const top = { v: 5 }, mid = Object.create(top), low = Object.create(mid);
		out.push(v(low), v(low), v(Object.create(Object.create({ v: 2 }))), v(Object.create(null)), v([]));
		mid.v = 6; out.push(v(low)); delete mid.v; top.v = 7; out.push(v(low));
		out.join()`)
	if err != nil {
		t.Fatal(err)
	}
	const others = "A,A,plain,A,TypeError,5,5,2,,,6,7"
	if got := s.VM().Text(val.Str()); got != others {
		t.Fatalf("got  %s\nwant %s", got, others)
	}
}
