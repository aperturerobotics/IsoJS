// known-broken: Array.prototype.findLast and findLastIndex missing
return [[1, 2, 3].findLast(x => x < 3), [1, 2, 3].findLastIndex(x => x > 5)]
