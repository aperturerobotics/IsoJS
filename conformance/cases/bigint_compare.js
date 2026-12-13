// known-broken: BigInt literal reads the wrong const slot and panics the host
return [10n > 5, 1n == 1, 0n == false]
