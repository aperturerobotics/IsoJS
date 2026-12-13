// known-broken: Set.prototype.union missing
return [...new Set([1, 2]).union(new Set([2, 3]))]
