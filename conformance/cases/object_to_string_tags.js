const t = x => Object.prototype.toString.call(x)
return [t(null), t([]), t(/x/), t(new Date(0))]
