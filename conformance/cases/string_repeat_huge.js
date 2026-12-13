// known-broken: String.prototype.repeat ignores the heap limit
try { 'x'.repeat(2 ** 30); return 'allocated' } catch (e) { return e.name }
