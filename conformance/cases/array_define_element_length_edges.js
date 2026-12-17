const tries = [
  () => Object.defineProperty([1], '0', {writable: true, enumerable: true, configurable: true}),
  () => Object.defineProperty([], 'length', {enumerable: true}),
  () => Object.defineProperty([], 'length', {configurable: true}),
  () => Object.defineProperty([], 'length', {get() {}}),
  () => Object.defineProperty(Object.freeze([1]), 'length', {value: 0}),
  () => Reflect.defineProperty(Object.freeze([1]), 'length', {value: 0}),
  () => Reflect.defineProperty([], 'length', {enumerable: true}),
  () => Object.defineProperty(new Uint8Array(2), '0', {writable: true}),
  () => Object.defineProperty(new Uint8Array(2), '0', {value: 3}),
  () => Object.defineProperty(new Uint8Array(2), '5', {value: 3}),
]
for (const t of tries) { try { console.log(t()) } catch (e) { console.log(e.message) } }
function f(a, b) { Object.defineProperty(arguments, '0', {enumerable: false}); Object.defineProperty(arguments, '1', {value: 9}); Object.defineProperty(arguments, '5', {value: 9}); return arguments }
console.log(f(1, 2))
