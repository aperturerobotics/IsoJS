// lang: typescript
class A { m(): void; m(a): void; m(a?) {} }
new A().m()
