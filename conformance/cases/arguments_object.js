const out = []
function f(a, b) { return arguments }
const x = f(1, 'two', 3)
try { out.push(Array.isArray(x), typeof x, x.length, x[0], x[2], Object.prototype.toString.call(x)) } catch (e) { out.push("E:"+String(e)) }
try { out.push(JSON.stringify(x), Object.keys(x).join(','), [...x].join(','), Array.prototype.slice.call(x, 1).join(',')) } catch (e) { out.push("E:"+String(e)) }
try { out.push(Object.getPrototypeOf(x) === Object.prototype, 'length' in x, Object.getOwnPropertyNames(x).join(',')) } catch (e) { out.push("E:"+String(e)) }
try { out.push(String(x), x.constructor === Object) } catch (e) { out.push("E:"+String(e)) }
function g(a) { a = 2; arguments[0] = 9; return [a, arguments[0], arguments.length] }
try { out.push(g(1).join(','), g().join(',')) } catch (e) { out.push("E:"+String(e)) }
function h() { const k = () => arguments[0]; return k(5) }
try { out.push(h(7)) } catch (e) { out.push("E:"+String(e)) }
function h2() { const k = () => () => arguments.length; return k()() }
try { out.push(h2(1, 2, 3)) } catch (e) { out.push("E:"+String(e)) }
function h3() { arguments = 4; return arguments }
try { out.push(h3(1)) } catch (e) { out.push("E:"+String(e)) }
function h4(a = arguments.length) { return a }
try { out.push(h4(), h4(undefined, 1)) } catch (e) { out.push("E:"+String(e)) }
function h5() { var arguments = 3; return arguments }
try { out.push(h5(1)) } catch (e) { out.push("E:"+String(e)) }
function h6(arguments) { return arguments }
try { out.push(h6(8)) } catch (e) { out.push("E:"+String(e)) }
function h7() { function inner() { return arguments[0] } return inner(2) + arguments[0] }
try { out.push(h7(10)) } catch (e) { out.push("E:"+String(e)) }
function h8() { const o = { m() { return arguments[0] } }; return o.m('m') }
try { out.push(h8('outer')) } catch (e) { out.push("E:"+String(e)) }
function h9(a) { x9 = arguments; return arguments === arguments }
try { out.push(h9(1)) } catch (e) { out.push("E:"+String(e)) }
function* gen() { yield arguments[0]; yield arguments.length }
try { out.push([...gen(4, 5)].join(',')) } catch (e) { out.push("E:"+String(e)) }
function h11() { delete arguments[0]; return [0 in arguments, arguments.length, JSON.stringify(arguments)] }
try { out.push(h11(1, 2).join(';')) } catch (e) { out.push("E:"+String(e)) }
function h12() { return Object.entries(arguments).join(';') }
try { out.push(h12('p', 'q')) } catch (e) { out.push("E:"+String(e)) }
function h13() { return arguments.hasOwnProperty('length') + ',' + Object.getOwnPropertyDescriptor(arguments, '0').enumerable + ',' + Object.getOwnPropertyDescriptor(arguments, 'length').enumerable }
try { out.push(h13(1)) } catch (e) { out.push("E:"+String(e)) }
return out
