const out = [];
try { class A { static ['prototype'] = 1; } } catch (e) { out.push(e.constructor.name + ': ' + e.message); }
class B { constructor() { Object.preventExtensions(this); } }
class C extends B { x = 1; }
try { new C(); } catch (e) { out.push(e.message); }
class D { constructor() { Object.defineProperty(this, 'y', { value: 0 }); } }
class E extends D { y = 1; }
try { new E(); } catch (e) { out.push(e.message); }
class F { constructor() { Object.defineProperty(this, 'z', { value: 0, writable: true, configurable: true }); } }
class G extends F { z = 2; }
out.push(JSON.stringify(Object.getOwnPropertyDescriptor(new G(), 'z')));
class H { static name = 'q'; static length = 3; }
out.push(H.name, H.length);
return out;
