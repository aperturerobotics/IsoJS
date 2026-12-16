// lang: typescript
const K = (1 as number) + (2 satisfies number) + (3!);
const big = ((4 as number) * 2) satisfies number;
function f<T>(x: T) { return x; }
const g = f<number>;
const C2 = (g as any)(5);
console.log(K, big, C2);
const o: any = { a: { b: 1 }, t: (s: TemplateStringsArray) => s[0] };
console.log(o?.a!.b, (o.t as any)`tag`, (o.t satisfies any)`t2`);
delete (o.a as any).b;
delete o?.a!;
console.log(JSON.stringify(o));
let x: number = 0;
(x satisfies number) = 1;
(x as number) += 2;
x! *= 3;
console.log(x);
const arr: number[] = [1, 2];
[arr[0]!, (arr[1] as number)] = [7, 8];
({ a: (o.q as any) } = { a: 9 });
console.log(arr, o.q);
class M {
  static { console.log("static block"); }
  accessor acc = 1;
  fn = (() => 1) as () => number;
  fn2 = function () {} satisfies Function;
  public method?(): void;
}
console.log(new M().fn(), new M().acc, M.name, new M().fn2.name);
const named = (function () {}) as any;
const named2 = (() => 0)!;
console.log(named.name, named2.name);
for (const k in o as object) console.log("key", k);
