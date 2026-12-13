// known-broken: typeof skips the temporal dead zone
try { typeof y; let y; return 'no' } catch (e) { return e.name }
