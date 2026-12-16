try { new Uint8Array(1 << 20).join("x".repeat(16)) } catch (e) { console.log(e.name, e.message) }
console.log(new Uint8Array(1 << 20).join("y").length)
