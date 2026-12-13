// known-broken: assignment to an undeclared name throws TypeError
try { undefinedVar = 1; return 'silent' } catch (e) { return e.name }
