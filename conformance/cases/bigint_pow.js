// known-broken: BigInt literal reads the wrong const slot and panics the host
return String(2n ** 64n)
