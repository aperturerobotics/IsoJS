const out = []
for (const [f, r] of [[Map.prototype.get, new Set()], [Set.prototype.add, {}], [Map.prototype.set, 1], [Set.prototype.has, null], [Map.prototype.forEach, []]]) {
  try { f.call(r, 1) } catch (x) { out.push(x.message) }
}
try { Object.getOwnPropertyDescriptor(Set.prototype, "size").get.call({}) } catch (x) { out.push(x.message) }
return out
