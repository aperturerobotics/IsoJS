// known-broken: Array.prototype.entries and keys missing
return [[1, 2].entries().next().value, [...[1, 2].keys()]]
