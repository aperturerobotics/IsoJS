// clock: now=0 zones=UTC:0
function t(name, f) { try { var r = f(); console.log(name, typeof r === "string" ? r : JSON.stringify(r)); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
t("objCtor", () => [typeof Object(5), typeof new Object({}), typeof Object(Symbol.iterator), typeof Object(1n), Object(null) instanceof Object]);
t("objCtorNew", () => [typeof new Object(Symbol.iterator), typeof new Object("s")]);
t("entriesAcc", () => [Object.entries({ get a() { return 1; }, b: 2 }), Object.values({ get a() { return 1; } })]);
t("entriesArrAcc", () => { var a = [1]; Object.defineProperty(a, "x", { get() { return 2; }, enumerable: true }); return [Object.entries(a), Object.keys(a)]; });
t("entriesStr", () => [Object.entries("ab"), Object.values("ab")]);
t("defPropsStr", () => Object.defineProperties({}, "ab"));
t("defPropsStr2", () => Object.defineProperties({}, ""));
t("defPropsGet", () => { var p = {}; Object.defineProperty(p, "x", { get() { return { value: 1 }; }, enumerable: true }); return Object.defineProperties({}, p); });
t("tags", () => [Symbol.iterator, new Error("x"), new TypeError("x"), [].values().map(x => x), (function* () { })(), new Map().entries(), "".matchAll(/a/g), Iterator.from({ next() { } })].map(v => Object.prototype.toString.call(v)));
t("tagsErr", () => { var e = new Error("x"); Object.defineProperty(e, Symbol.toStringTag, { value: undefined }); return Object.prototype.toString.call(e); });
t("fnToStr", () => Function.prototype.toString.call(5));
t("fnToStr2", () => Function.prototype.toString.call({}));
t("fnName", () => { function f() { } Object.defineProperty(f, "name", { value: 5 }); var g = () => 1; Object.defineProperty(g, "name", { value: undefined }); return [String(f), String(g), String(Math.max.bind(null))]; });
t("fnNameNative", () => { var m = Math.max; Object.defineProperty(m, "name", { value: 7 }); return String(m); });
t("applyPrim", () => Reflect.apply(Math.max, null, 5));
t("applyPrim2", () => Math.max.apply(null, "ab"));
t("applyPrim3", () => Math.max.apply(null, 5));
t("constructBound", () => { function F() { } var B = F.bind(); var e = Reflect.construct(Error, ["m"], B); return [e instanceof Error, e.message]; });
t("constructProto", () => { function F() { } F.prototype = 5; var e = Reflect.construct(Error, ["m"], F); return [Object.getPrototypeOf(e) === Error.prototype]; });
t("aggr", () => { var e = new AggregateError(new Set([1, 2]), "m", { cause: 0 }); return [e.errors, e.message, e.cause]; });
t("aggr2", () => { var e = new AggregateError({ [Symbol.iterator]() { var i = 0; return { next() { return { done: i > 1, value: i++ }; } }; } }); return [e.errors, e.message]; });
t("aggr3", () => { function* g() { yield 1; } var e = new AggregateError(g(), undefined, undefined); return [e.errors, "cause" in e]; });
console.time("a"); console.timeLog("a", { x: 1 }, [2]); console.timeEnd("a"); console.timeLog("zz"); console.timeEnd("zz"); console.time(); console.timeEnd();
console.table([{ a: 1, get b() { return 2; } }, { a: 3 }]);
console.table({ r: { get x() { return 1; } } });
