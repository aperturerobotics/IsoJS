const out = []
Promise.resolve().then(() => out.push("t1")).then(() => console.log("late t2")).then(() => console.log("late t3"))
out.push("main")
return out
