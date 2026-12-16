"use strict"
const a = Object.freeze([1])
try { a[0] = 2 } catch (e) { console.log(e.message) }
try { a[1] = 2 } catch (e) { console.log(e.message) }
const o = Object.preventExtensions({})
try { o.x = 1 } catch (e) { console.log(e.message) }
