const d = {}
Object.defineProperty(d, 'value', Object.getOwnPropertyDescriptor(Map.prototype, 'size'))
try { Object.defineProperty({}, 'x', d); console.log('ok') } catch (e) { console.log(e.message) }
const d2 = {}
Object.defineProperty(d2, 'enumerable', Object.getOwnPropertyDescriptor(Function.prototype, 'caller'))
try { Object.defineProperty({}, 'x', d2); console.log('ok') } catch (e) { console.log(e.message) }
