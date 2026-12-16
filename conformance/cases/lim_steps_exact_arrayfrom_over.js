// limits: steps=217
function*g(){yield 1;yield 2};Array.from(g(),x=>x).length+Array.from("abc").length+Array.from({length:3,0:1},x=>x).length
