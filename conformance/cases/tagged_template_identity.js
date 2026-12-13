// A tagged template site returns one frozen strings array for every
// evaluation; distinct sites with the same text return distinct arrays.
function tag(strings) { return strings }
const site = () => tag`a${1}b`
const loop = []
for (let i = 0; i < 3; i++) loop.push(tag`x${i}y`)
console.log(site() === site())
console.log(loop[0] === loop[1], loop[1] === loop[2])
console.log(loop[0] === tag`x${0}y`)
console.log(Object.isFrozen(site()), Object.isFrozen(site().raw))
