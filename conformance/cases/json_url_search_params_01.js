console.log(JSON.stringify(new URLSearchParams("a=1&b=2")))
console.log(JSON.stringify({ q: new URLSearchParams("x=y"), h: 1 }))
console.log(JSON.stringify([new URLSearchParams("")], null, 1))
