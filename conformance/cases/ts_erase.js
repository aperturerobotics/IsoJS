// lang: typescript
type Pair<T> = [T, T];
interface Shape { area(): number; readonly name?: string }
declare const ambient: number;
declare function ambientFn(x: number): string;
declare class AmbientClass { x: number }
declare enum AmbientEnum { A }
declare module "ambient-mod" { export const v: number; }
declare global { interface Window { x: number } }
declare namespace AmbientNs { const y: number; }
namespace TypeOnly { export type T = number; export interface I {} ; }
namespace Nested.Inner { export type U = string; }
function overload(x: number): number;
function overload(x: string): string;
function overload(x: any): any { return x; }
abstract class Base<T> {
  [key: string]: unknown;
  declare tag: string;
  abstract size: number;
  abstract measure(): number;
  describe(this: Base<T>): string { return "base " + this.measure(); }
}
class Square extends Base<number> implements Shape {
  size = 2;
  private readonly side: number = 3;
  static count: number = 0;
  measure(): number { return this.side * this.side; }
  area(): number { return this.measure(); }
  log(): void;
  log(m?: string): void { console.log("log", m ?? "none"); }
}
const sq = new Square();
let n: number = 5 as number;
let m = (n satisfies number) + 1;
let o = { a: 1 }!;
const p: Pair<number> = [1, 2];
const id = <T,>(x: T): T => x;
const inst = id<string>;
function opt(a?: number, ...rest: number[]): number { return (a ?? 0) + rest.length; }
let x2: number;
x2! = 7;
(x2 as any) = 8;
let obj = { k: 1 };
(obj as any).k = 2;
(obj!).k += 3;
for (const k of [1, 2] as number[]) console.log("of", k);
console.log(sq.area(), sq.describe(), m, o.a, p, inst("s"), opt(1, 2, 3), x2, obj.k, Square.count);
console.log(typeof ambient === "undefined" ? "ambient erased" : "?");
export type { Shape };
export interface Exported {}
export declare const e1: number;
