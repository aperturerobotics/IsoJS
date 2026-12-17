function t(name, f) { try { var r = f(); console.log(name, typeof r === "string" ? r : JSON.stringify(r)); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
t("ro1", () => { function f(a) { Object.defineProperty(arguments, "0", { writable: false }); arguments[0] = 3; return [a, arguments[0], Object.getOwnPropertyDescriptor(arguments, "0")]; } return f(1); });
t("ro2", () => { function f(a) { Object.defineProperty(arguments, "0", { writable: false }); var k = "0"; arguments[k] = 3; return [arguments[0], Object.getOwnPropertyDescriptor(arguments, "0")]; } return f(1); });
t("ro3", () => { function f(a) { Object.defineProperty(arguments, "0", { value: 7, writable: false }); arguments[0]++; return [arguments[0]]; } return f(1); });
t("ro4", () => { function f(a) { Object.defineProperty(arguments, "0", { enumerable: false }); arguments[0] = 4; return [arguments[0], Object.keys(arguments), Object.getOwnPropertyDescriptor(arguments, "0")]; } return f(1); });
t("ro5", () => { function f(a) { Object.defineProperty(arguments, "0", { writable: false }); return [Object.getOwnPropertyDescriptor(arguments, "0"), arguments.length, [...arguments]]; } return f(1, 2); });
t("ro6", () => { function f(a) { Object.defineProperty(arguments, "1", { writable: false, value: 8 }); arguments[1] = 3; return [arguments[1], arguments.length]; } return f(1, 2); });
t("roObj", () => { var o = {}; Object.defineProperty(o, "x", { value: 1 }); o.x = 2; return o.x; });
t("roArgsFrozen", () => { function f(a) { Object.freeze(arguments); arguments[0] = 3; return arguments[0]; } return f(1); });
t("acc", () => { function f(a) { Object.defineProperty(arguments, "0", { get() { return 9; } }); arguments[0] = 3; return [arguments[0]]; } return f(1); });
