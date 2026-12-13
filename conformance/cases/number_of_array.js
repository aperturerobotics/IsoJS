// known-broken: Number does not apply ToPrimitive to arrays
return [Number([5]), Number([]), Number('12px')]
