// known-broken: JSON.stringify serializes BigInt instead of throwing
try { JSON.stringify(1n); return 'no' } catch (e) { return e.name }
