class A {}
try { A(); return 'no' } catch (e) { return e.name }
