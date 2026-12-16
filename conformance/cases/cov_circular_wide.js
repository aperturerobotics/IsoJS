const root = { k: 1 }
const holder = { root }
let head = { n: 0 }
let cur = head
for (let i = 1; i < 20; i++) { cur.next = { n: i, side: { s: i } }; cur = cur.next }
root.chain = head
cur.back = holder
try { root.loop = holder } catch (e) { console.log(e.name, e.message) }
try { cur.root = root } catch (e) { console.log(e.name, e.message) }
console.log(root.chain.next.n, Object.keys(root))
