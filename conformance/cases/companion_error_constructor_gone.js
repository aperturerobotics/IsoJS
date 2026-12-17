// A built-in accessor names its owner by the prototype's constructor, as
// it finds it when the read fails: an inherited one once deleted, and
// none when it is no function.
const g = Object.getOwnPropertyDescriptor(Map.prototype, 'size').get
try { console.log(delete Map.prototype.constructor) } catch (e) { console.log('del threw', e.message) }
try { console.log(g.call({})) } catch (e) { console.log('get threw', e.message) }
try { Set.prototype.constructor = 5; console.log(Set.prototype.constructor) } catch (e) { console.log('set threw', e.message) }
const sg = Object.getOwnPropertyDescriptor(Set.prototype, 'size').get
try { console.log(sg.call({})) } catch (e) { console.log('sget threw', e.message) }
