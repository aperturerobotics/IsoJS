try { console.log(+{ valueOf() { return {} }, toString() { return "7" } }) } catch (e) { console.log(e.name, e.message) }
try { console.log(+{ valueOf() { return {} }, toString() { return {} } }) } catch (e) { console.log(e.name, e.message) }
try { console.log(`${{ [Symbol.toPrimitive]() { return 1 } }}`, `${{ [Symbol.toPrimitive]: undefined, toString() { return "t" } }}`) } catch (e) { console.log(e.name, e.message) }
try { console.log(`${{ [Symbol.toPrimitive]: 5 }}`) } catch (e) { console.log(e.name, e.message) }
try { console.log(`${{ [Symbol.toPrimitive]() { return {} } }}`) } catch (e) { console.log(e.name, e.message) }
try { console.log(1 + { [Symbol.toPrimitive](h) { return h } }, `${{ [Symbol.toPrimitive](h) { return h } }}`, +{ [Symbol.toPrimitive](h) { return h.length } }) } catch (e) { console.log(e.name, e.message) }
try { console.log(Symbol() + "") } catch (e) { console.log(e.name, e.message) }
try { console.log(+Symbol()) } catch (e) { console.log(e.name, e.message) }
try { console.log(1n + 1) } catch (e) { console.log(e.name, e.message) }
try { console.log(+1n) } catch (e) { console.log(e.name, e.message) }
try { console.log(Number(1n), Number("0x1f"), Number("0b11"), Number("0o7"), Number(" 1e3 "), Number("1_0"), Number("Infinity"), Number("-Infinity"), Number("+.5"), Number("."), Number("0x"), Number(""), Number(null), Number([5]), Number([1, 2])) } catch (e) { console.log(e.name, e.message) }
try { console.log(BigInt("0x1f"), BigInt(" 12 "), BigInt(true), BigInt("")) } catch (e) { console.log(e.name, e.message) }
try { console.log(BigInt("1.5")) } catch (e) { console.log(e.name, e.message) }
try { console.log(BigInt(1.5)) } catch (e) { console.log(e.name, e.message) }
try { console.log(BigInt(Symbol())) } catch (e) { console.log(e.name, e.message) }
try { console.log(String(Symbol("x")), String(null), String([null]), String({}), `${[1, [2]]}`) } catch (e) { console.log(e.name, e.message) }
try { console.log(parseInt("0x"), parseInt("123", 37), parseInt("z", 36), parseInt("-0"), parseFloat("1e"), parseFloat("-.5e-3x"), parseFloat("Infinityx")) } catch (e) { console.log(e.name, e.message) }
try { console.log([1] == 1, null == 0, undefined == null, "1" == 1n, 1n == true, Symbol.iterator == Symbol.iterator, {} == "[object Object]", 2n > 1, "a" < 1n, 1n < "x") } catch (e) { console.log(e.name, e.message) }
