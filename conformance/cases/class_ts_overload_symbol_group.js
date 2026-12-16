// lang: typescript
class A { [Symbol.iterator](): any; [Symbol.iterator]() { return [][Symbol.iterator]() } }
[...new A()].length
