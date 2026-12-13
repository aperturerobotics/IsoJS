const m = new Map([[NaN, 1], [0, 2]])
return [m.get(NaN), m.get(-0), m.size]
