// known-broken: BigInt literal reads the wrong const slot and panics the host
return [String(-7n / 2n), String(-7n % 2n)]
