function t(name, f) { try { var r = f(); console.log(name, typeof r === "string" ? r : JSON.stringify(r)); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
t("k1", () => { function f(a) { Object.defineProperty(arguments, "0", { writable: false }); return [Object.keys(arguments), Object.getOwnPropertyNames(arguments), Object.values(arguments)]; } return f(1, 2); });
t("k2", () => { var o = { b: 1 }; o[1] = 2; o[0] = 3; return Object.keys(o); });
t("k3", () => { function f(a) { arguments.x = 5; return [[...arguments], Object.keys(arguments)]; } return f(1, 2); });
t("k4", () => { function f(a) { delete arguments[0]; arguments.x = 1; arguments[0] = 5; return [Object.keys(arguments), [...arguments]]; } return f(1, 2); });
t("k5", () => { function f(a) { arguments[5] = 9; return [Object.keys(arguments), [...arguments], arguments.length]; } return f(1, 2); });
t("k6", () => { function f(a) { Object.defineProperty(arguments, "0", { writable: false }); arguments[0] = 3; delete arguments[0]; return [Object.keys(arguments), arguments[0], [...arguments]]; } return f(1, 2); });
t("k7", () => { function f(a) { Object.defineProperty(arguments, "0", { get() { return 9; }, enumerable: true }); return [Object.keys(arguments), [...arguments]]; } return f(1, 2); });
t("k8", () => { function f(a) { Object.preventExtensions(arguments); delete arguments[0]; arguments[0] = 4; return [Object.keys(arguments)]; } return f(1, 2); });
t("k9", () => { function f(a) { Object.defineProperty(arguments, "0", { writable: false }); Object.preventExtensions(arguments); arguments[0] = 4; return [arguments[0]]; } return f(1, 2); });
t("k10", () => { function f(a) { Object.defineProperty(arguments, "0", { writable: false }); Object.defineProperty(arguments, "0", { value: 5, writable: true }); return [Object.keys(arguments), [...arguments]]; } return f(1, 2); });
t("k11", () => { function f(a) { Object.defineProperty(arguments, "0", { writable: false }); for (var k in arguments) console.log("in", k); return 0; } return f(1, 2); });
