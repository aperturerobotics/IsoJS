const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// The hidden function constructors and their prototypes' tags.
const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor
const GeneratorFunction = Object.getPrototypeOf(function* () {}).constructor
const AsyncGeneratorFunction = Object.getPrototypeOf(async function* () {}).constructor
console.log(AsyncFunction.name, GeneratorFunction.name, AsyncGeneratorFunction.name, Object.getPrototypeOf(AsyncFunction) === Function)
console.log(Object.prototype.toString.call(async () => {}), Object.prototype.toString.call(function* () {}), Object.prototype.toString.call(async function* () {}))
console.log(AsyncFunction.prototype[Symbol.toStringTag], GeneratorFunction.prototype[Symbol.toStringTag], AsyncGeneratorFunction.prototype[Symbol.toStringTag])
console.log(t(() => new GeneratorFunction('yield 1')().next().value), t(() => typeof AsyncFunction('return 1')))
