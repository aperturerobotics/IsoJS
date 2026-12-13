// known-broken: error messages differ from psychoscript
const out = [];
function t(name, fn) { try { out.push(name + ": " + JSON.stringify(fn())); } catch (e) { out.push(name + ": " + e.name + ": " + e.message); } }
t("array length readonly", () => Object.defineProperty([1], "length", { writable: false }));
t("array toString null", () => Array.prototype.toString.call(null));
t("array with range", () => [1, 2].with(5, 0));
t("array with negative", () => [1, 2].with(-3, 0));
t("u8 with range", () => new Uint8Array(2).with(9, 1));
t("object proto bad", () => Object.setPrototypeOf({}, 1));
t("object create bad", () => Object.create(5));
t("object assign target", () => Object.assign(1, { a: 1 }));
t("object assign null", () => Object.assign(null, { a: 1 }));
t("from entries bad", () => Object.fromEntries([1]));
t("from entries null", () => Object.fromEntries([null]));
t("get proto null", () => Object.getPrototypeOf(null));
t("get proto undefined", () => Object.getPrototypeOf(undefined));
t("toLocaleString null", () => Object.prototype.toLocaleString.call(null));
t("valueOf null", () => Object.prototype.valueOf.call(undefined));
t("fn toString receiver", () => Function.prototype.toString.call({}));
t("map no new", () => Map());
t("set no new", () => Set());
t("map bad entry", () => new Map([1]));
t("map bad entry str", () => new Map(["ab"]));
t("promise no new", () => Promise(() => {}));
t("promise no executor", () => new Promise());
t("promise number executor", () => new Promise(5));
t("promise native executor", () => typeof new Promise(Math.max));
t("in non object", () => "a" in 5);
t("instanceof no proto", () => { const f = () => {}; return {} instanceof f });
t("instanceof not callable", () => ({}) instanceof {});
t("instanceof number", () => 1 instanceof 5);
try { await Promise.try(5) } catch (e) { out.push("promise try: " + e.name + ": " + e.message) }
return out;
