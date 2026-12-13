// known-broken: BigInt literal reads the wrong const slot and panics the host
return String(1n << 100n)
