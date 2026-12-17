// limits: steps=1000
// A for-of over an array that grows each pass charges its back edge on the
// inline array step too, so the step limit ends it.
const a = [1]
for (const x of a) a.push(x)
