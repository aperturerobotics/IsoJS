const a = [1]
a[-1] = 5
a["01"] = 6
a[1.5] = 7
console.log(a.length, Object.keys(a))
