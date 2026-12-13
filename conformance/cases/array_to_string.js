// known-broken: ToPrimitive gives [object Object] for arrays
return [String([1, [2, 3]]), [1] + [2], `${[1, 2]}`]
