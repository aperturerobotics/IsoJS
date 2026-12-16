// lang: typescript
const o: any = { a: { b: 3 } }
const r = [o?.a!, o?.a!.b, (o!)?.a]
r
