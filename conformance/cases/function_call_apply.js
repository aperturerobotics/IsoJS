function f() { return this.x }
return f.call({ x: 1 }) + f.apply({ x: 2 }, [])
