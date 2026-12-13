// known-broken: Array.prototype.flatMap missing
return [1, 2, 3].flatMap(x => [x, [x]])
