"use strict";
const fr = Object.freeze([1, 2]);
try { fr[0] = 9; } catch (e) { console.log(e.name, e.message); }
try { fr[2] = 9; } catch (e) { console.log(e.name, e.message); }
const o = Object.freeze({ a: 1 });
const k = "a";
try { o[k] = 2; } catch (e) { console.log(e.name, e.message); }
const ro = {}; Object.defineProperty(ro, "x", { value: 1 });
try { ro.x = 2; } catch (e) { console.log(e.name, e.message); }
try { ro[k] = 2; } catch (e) { console.log(e.name, e.message); }
function* g() { yield 1; }
const it = [1].values();
console.log(String(Object.getPrototypeOf(it)), Object.prototype.toString.call(it));
