// lang: typescript
const a = 1 as const;
let s = "x" as string;
console.log(a, s, (<any>s));
