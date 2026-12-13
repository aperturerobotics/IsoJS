const o = {}
o.self = o
try { JSON.stringify(o); return 'no' } catch (e) { return e.name }
