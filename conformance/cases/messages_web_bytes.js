// known-broken: error messages differ from psychoscript
const out = [];
function t(name, fn) { try { out.push(name + ": " + JSON.stringify(fn())); } catch (e) { out.push(name + ": " + e.name + ": " + e.message); } }
t("buffer compare bad", () => Buffer.from("a").compare("b"));
t("buffer equals bad", () => Buffer.from("a").equals(5));
t("encodeInto bad", () => new TextEncoder().encodeInto("a", []));
t("encodeInto u16", () => new TextEncoder().encodeInto("a", new Uint16Array(2)));
t("regexp flags bad", () => new RegExp("a", 5));
t("regexp flags object", () => new RegExp("a", {}));
t("url none", () => new URL());
t("url canParse none", () => URL.canParse());
t("url parse none", () => URL.parse());
t("typed index", () => { const a = new Uint8Array(2); return Object.defineProperty(a, "5", { value: 1 }) });
t("typed index neg", () => { const a = new Float64Array(2); return Object.defineProperty(a, "-1", { value: 1 }) });
const p = Promise.resolve().then(() => p);
try { await p } catch (e) { out.push("cycle: " + e.name + ": " + e.message) }
return out;
