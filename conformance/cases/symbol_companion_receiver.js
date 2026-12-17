const size = Object.getOwnPropertyDescriptor(Map.prototype, 'size')
const desc = Object.getOwnPropertyDescriptor(Symbol.prototype, 'description')
console.log(desc.configurable, desc.enumerable)
Object.defineProperty(Symbol.prototype, 'foo', size)
try { console.log(Symbol.iterator.foo) } catch (e) { console.log(e.message) }
try { console.log(Symbol.asyncIterator['foo']) } catch (e) { console.log(e.message) }
try { const {foo} = Symbol.iterator; console.log(foo) } catch (e) { console.log(e.message) }
try { console.log(`${Symbol.iterator.foo}`) } catch (e) { console.log(e.message) }
try { Object.defineProperty(Symbol.prototype, 'description', size); console.log(Symbol.iterator.description) } catch (e) { console.log(e.message) }
console.log(Symbol.iterator.description)
