// lang: typescript
namespace Empty {}
namespace OnlyTypes { ; type T = 1; declare const c: number; export declare function f(): void; namespace Deeper { interface I {} } }
module Legacy { type L = 1; }
abstract class Abs { abstract x: number; static override?: number; }
console.log("ns", typeof Abs);
