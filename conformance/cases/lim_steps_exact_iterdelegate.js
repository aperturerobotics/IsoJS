// limits: steps=656
function*h(){try{yield 1}catch(e){yield 2}};function*g(){yield* h();yield* [3,4]};const it=g();it.next();it.throw(5).value+[...g()].length
