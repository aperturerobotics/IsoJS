function F() {}
const G = F.bind(null)
console.log(new F() instanceof G)
