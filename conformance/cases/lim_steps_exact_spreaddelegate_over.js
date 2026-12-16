// limits: steps=402
function*h(){yield 3};function*g(){yield* h();yield* [4,5]};[...g()].length
