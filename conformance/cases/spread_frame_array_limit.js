// limits: array=3
var out = "";
function t(name, f) { try { out += name + " " + JSON.stringify(f()) + "\n"; } catch (e) { out += name + " throws " + e.constructor.name + " " + e.message + "\n"; } }
function f() { Object.defineProperty(arguments, Symbol.iterator, { get() { return function* () { yield 1; yield 2; yield 3; yield 4; }; } }); return [...arguments].length; }
t("before", () => f(1));
var AIP = Object.getPrototypeOf([][Symbol.iterator]());
var n = AIP.next; AIP.next = function () { return n.call(this); }; AIP.next = n;
t("after", () => f(1));
function g3() { Object.defineProperty(arguments, Symbol.iterator, { get() { return function* () { yield 1; yield 2; yield 3; }; } }); return [...arguments].length; }
t("three", () => g3(1));
console.log(out);
