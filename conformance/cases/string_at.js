// known-broken: String.prototype.at missing
return ['abc'.at(-1), 'abc'.at(5) ?? 'u']
