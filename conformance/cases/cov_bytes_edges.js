try { const d = new DataView(new ArrayBuffer(16)); d.setBigInt64(0, -5n); d.setBigUint64(8, 2n ** 64n - 1n, true); console.log(d.getBigInt64(0), d.getBigUint64(8, true), d.getBigInt64(8), new BigInt64Array(d.buffer), new BigUint64Array(d.buffer)) } catch (e) { console.log(e.name, e.message) }
try { const d = new DataView(new ArrayBuffer(16)); d.setInt8(0, 300); d.setUint8(1, -1); d.setInt16(2, 70000); d.setUint16(4, -2, true); d.setInt32(6, 2 ** 33 + 5); d.setUint32(10, -1); d.setFloat32(12, 1.1); console.log([...new Uint8Array(d.buffer)], d.getFloat32(12), d.getInt16(2, true)) } catch (e) { console.log(e.name, e.message) }
try { const d = new DataView(new ArrayBuffer(8)); d.setFloat64(0, NaN); d.setFloat64(0, Infinity, true); console.log(d.getFloat64(0, true), d.getInt8(7)); d.setFloat16 && d.setFloat16(0, 1.5); console.log(d.getFloat16 ? d.getFloat16(0) : "nof16") } catch (e) { console.log(e.name, e.message) }
try { new DataView(new ArrayBuffer(4)).getInt32(2) } catch (e) { console.log(e.name, e.message) }
try { new DataView(new ArrayBuffer(4)).setBigInt64(0, 1) } catch (e) { console.log(e.name, e.message) }
try { new DataView(new ArrayBuffer(8)).setBigInt64(0, 1n, true); console.log("ok") } catch (e) { console.log(e.name, e.message) }
try { const a = new BigInt64Array(2); a[0] = 5n; a[1] = -1n; console.log(a, a.join("|"), a.toString(), [...a.entries()]) } catch (e) { console.log(e.name, e.message) }
try { const a = new BigInt64Array(2); a[0] = 1 } catch (e) { console.log(e.name, e.message) }
try { const a = new Int16Array([1, -2, 3]); console.log(a.join(), a.join(""), new Float32Array([1.5, NaN]).join("-"), new Uint8Array([]).join()) } catch (e) { console.log(e.name, e.message) }
try { console.log(new Uint8Array(new ArrayBuffer(8), 2), new Uint8Array(new ArrayBuffer(8), 2, 3).length, new Int32Array([1.7, -1.7, NaN, Infinity, 2 ** 32 + 3]), new Uint8ClampedArray([300, -5, 1.5, 2.5, NaN])) } catch (e) { console.log(e.name, e.message) }
try { new Int32Array(new ArrayBuffer(7)) } catch (e) { console.log(e.name, e.message) }
try { new Int32Array(new ArrayBuffer(8), 1) } catch (e) { console.log(e.name, e.message) }
try { new Uint8Array(-1) } catch (e) { console.log(e.name, e.message) }
try { const a = new Uint8Array(4); Object.defineProperty(a, "0", { get() { return 1 } }) } catch (e) { console.log(e.name, e.message) }
try { const a = new Uint8Array(4); a.foo = 1; a[10] = 5; a["-0"] = 2; a["1.5"] = 3; console.log(a.foo, a[10], a["-0"], a["1.5"], Object.keys(a)) } catch (e) { console.log(e.name, e.message) }
try { console.log(Uint8Array.from("123"), Uint8Array.from({ length: 2, 0: 7 }), Uint8Array.of(1, 2), Uint8Array.from([1, 2], x => x * 3), Uint8Array.from(new Set([9]))) } catch (e) { console.log(e.name, e.message) }
try { console.log(Uint8Array.fromBase64 ? Uint8Array.fromBase64("aGk=") : "nofb", Uint8Array.fromHex ? Uint8Array.fromHex("ff00") : "nofh") } catch (e) { console.log(e.name, e.message) }
try { console.log(Uint8Array.fromBase64("aGk"), Uint8Array.fromBase64("aG k=\n"), Uint8Array.fromBase64("_-8", { alphabet: "base64url" })) } catch (e) { console.log(e.name, e.message) }
try { Uint8Array.fromBase64("a===") } catch (e) { console.log(e.name, e.message) }
try { Uint8Array.fromBase64("aGk=", { lastChunkHandling: "strict" }); Uint8Array.fromBase64("aGl", { lastChunkHandling: "strict" }) } catch (e) { console.log(e.name, e.message) }
try { console.log(Uint8Array.fromBase64("aGl", { lastChunkHandling: "stop-before-partial" })) } catch (e) { console.log(e.name, e.message) }
try { console.log(new Uint8Array([104, 105, 255]).toBase64(), new Uint8Array([251]).toBase64({ alphabet: "base64url", omitPadding: true }), new Uint8Array([1, 171]).toHex()) } catch (e) { console.log(e.name, e.message) }
try { Uint8Array.fromHex("abc") } catch (e) { console.log(e.name, e.message) }
try { const t = new Uint8Array(4); console.log(t.setFromBase64("aGVsbG8="), t, t.setFromHex("0102zz")) } catch (e) { console.log(e.name, e.message) }
try { console.log(new TextDecoder().decode(new Uint8Array([0xe2, 0x82, 0xac, 0xff, 0xc0, 0x80])), new TextDecoder("utf-8", { fatal: false, ignoreBOM: true }).decode(new Uint8Array([0xef, 0xbb, 0xbf, 65])), new TextDecoder().decode()) } catch (e) { console.log(e.name, e.message) }
try { new TextDecoder("utf-8", { fatal: true }).decode(new Uint8Array([0xff])) } catch (e) { console.log(e.name, e.message) }
try { console.log(new TextEncoder().encode("a\ud800€"), new TextEncoder().encodeInto("héllo", new Uint8Array(3))) } catch (e) { console.log(e.name, e.message) }
