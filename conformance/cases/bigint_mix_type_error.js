// known-broken: BigInt literal reads the wrong const slot and panics the host
try { 1n + 1 } catch (e) { return e.name }
