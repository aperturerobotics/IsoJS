// known-broken: class constructors are callable without new (no class flag on FuncProto)
class A {}
try { A(); return 'no' } catch (e) { return e.name }
