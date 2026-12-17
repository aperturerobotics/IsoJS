// limits: array=3
let out = "";
const t = (name, f) => { try { const r = f(); out += name + " " + r.length + "\n"; } catch (e) { out += name + " " + e.constructor.name + " " + e.message + "\n"; } };
t("fromStr", () => Buffer.from("abcd"));
t("fromStr3", () => Buffer.from("abc"));
t("fromB64", () => Buffer.from("YWJjZA==", "base64"));
t("fromLen", () => Buffer.from({ length: 4 }));
t("fromLen3", () => Buffer.from({ length: 3 }));
t("cbf", () => Buffer.copyBytesFrom(new Uint16Array(2)));
t("concat", () => Buffer.concat([Buffer.from("ab"), Buffer.from("cd")]));
t("concatLen", () => Buffer.concat([Buffer.from("ab")], 4));
console.log(out);
