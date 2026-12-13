// known-broken: Array.prototype.splice missing
const a = [1, 2, 3, 4, 5]
return [a.splice(1, 2, 'a', 'b', 'c'), a]
