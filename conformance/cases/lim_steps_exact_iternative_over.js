// limits: steps=204
const o={[Symbol.iterator](){return [1,2][Symbol.iterator]()}};let s=0;for(const x of o)s+=x;function f(){return [...arguments].length}s+f(1,2)
