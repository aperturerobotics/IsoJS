// lang: typescript
import type { Foo } from "some-module";
import { type Bar, type Baz } from "other-module";
export type * from "types-module";
export { type Qux } from "q-module";
console.log("type imports erased");
