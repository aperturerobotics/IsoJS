// known-broken: forEach visits holes
let c = 0
;[1, , 3].forEach(() => c++)
return c
