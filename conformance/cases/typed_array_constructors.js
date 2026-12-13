const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Int32Array and the abstract %TypedArray% constructor.
const a = new Int32Array([1, -2, 2 ** 31, 3.9])
console.log(String(a), a.length, a.byteLength, Int32Array.BYTES_PER_ELEMENT, Int32Array.name, Int32Array.length)
const TypedArray = Object.getPrototypeOf(Int32Array)
console.log(JSON.stringify(TypedArray.name), t(() => new TypedArray()), t(() => TypedArray()), typeof TypedArray.from, typeof TypedArray.prototype)
console.log(a[Symbol.toStringTag], Object.prototype.toString.call(a), Object.prototype.toString.call(new BigInt64Array(1)))
console.log(String(new Int32Array(new ArrayBuffer(8), 4)), t(() => new Int32Array(new ArrayBuffer(6))), t(() => new Int32Array(new ArrayBuffer(8), 2)))
