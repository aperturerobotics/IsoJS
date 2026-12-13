// known-broken: Array.prototype.reduceRight missing
return [1, 2, 3].reduceRight((a, b) => a + '-' + b)
