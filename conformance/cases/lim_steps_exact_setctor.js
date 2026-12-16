// limits: steps=309
function*g(){yield 1;yield 2};new Set(g()).size+new Set([1,2,1]).size
