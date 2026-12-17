// A typed array join past the longest string throws a RangeError.
for (const T of [Uint8Array, Int16Array, Float64Array, BigInt64Array]) {
  try {
    new T(9000000).join()
  } catch (e) {
    console.log(T.name, e.name, e.message)
  }
}
console.log(new Int16Array(3).join("--"))
