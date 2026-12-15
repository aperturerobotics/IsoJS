// A fused local[i - k] access takes the key i - k would: a string index
// converts to a number, a BigInt index fails, and an object converts once.
const out = []
function t(f) { try { out.push(f()) } catch (e) { out.push("E:" + String(e).slice(0, 50)) } }
t(() => { const a = [10, 20, 30]; let s = 0; for (let i = 1; i < 3; i++) { const x = a[i - 1]; s += x } return s })
t(() => { const a = [10, 20, 30]; const i = "2"; const x = a[i - 1]; return x })
t(() => { const a = [10, 20, 30]; const i = "2"; return a[i - 1] })
t(() => { const a = { "-1": "neg" }; const i = 0; const x = a[i - 1]; return x })
t(() => { const a = { "-1": "neg" }; const i = 0; return a[i - 1] })
t(() => { const a = [1, 2]; const i = 1n; const x = a[i - 1]; return x })
t(() => { const a = [1, 2]; const i = 1n; return a[i - 1] })
t(() => { let n = 0; const a = [7, 8]; const i = { valueOf() { n++; return 2 } }; const x = a[i - 1]; return [x, n] })
t(() => { const a = [7, 8]; const i = "x"; const x = a[i - 1]; return x })
t(() => { const a = [5, 6, 7]; const i = 300; const x = a[i - 299]; return x })
t(() => { const a = []; a[-255] = "far"; const i = 0; const x = a[i - 255]; return x })
return out
