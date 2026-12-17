// Long ASCII case changes, slices and trims, Math with a primitive second
// argument, and replace results whose conversion throws.
const out = [];
const t = (name, f) => { try { out.push([name, f()]); } catch (e) { out.push([name, e.constructor.name, e.message]); } };
const long = "abcdefghij".repeat(8);
t("upperLong", () => long.toUpperCase().slice(0, 12));
t("lowerLong", () => long.toUpperCase().toLowerCase().slice(0, 12));
t("upperMid", () => "abcdefghij".repeat(3).toUpperCase());
t("sliceLong", () => [long.slice(1, 90).length, long.substring(2, 80).length, long.substr(3, 70).length]);
t("n1Prim", () => [Math.atan2(1, "2"), Math.pow(2, "3"), Math.atan2(1, true), Math.pow(2, null), Math.imul(3, "4"), Math.max(1, "5")]);
t("repConvThrow", () => "a".replace("a", () => ({ toString() { throw new Error("conv"); } })));
t("repConvThrow16", () => "éa".replaceAll("a", () => ({ toString() { throw new Error("conv16"); } })));
t("trimLong", () => [(" " + long + " ").trim().length, (" " + long).trimStart().length, (long + " ").trimEnd().length]);
t("trimWide", () => [" \u00e9x ".trim(), " \u00e9x".trimStart(), "\u00e9x ".trimEnd()]);
console.log(JSON.stringify(out));
