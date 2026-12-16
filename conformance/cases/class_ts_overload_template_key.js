// lang: typescript
class A { [`m`](): void; m() { return 2 } }
new A().m()
