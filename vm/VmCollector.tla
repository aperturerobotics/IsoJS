---------------------------- MODULE VmCollector ----------------------------
(***************************************************************************)
(* The VM collector of discuss/2026/12/20261216-isojs-vm-collector.org,    *)
(* option B: a stop the world mark at a safe point, then a lazy sweep that *)
(* the allocator runs ahead of itself while the program continues.         *)
(*                                                                         *)
(* A slot is an object or string slot of vm.Heap or vm.Strings, named by   *)
(* number (Id, StrID). The holders that can name one are:                  *)
(*   roots   the Vm fields the root scan visits: Stack, Frames, Cells,     *)
(*           Globals, Consts, templates, Jobs, Inbox, Coroutines,          *)
(*           pendingThrow, Realm, Host, bigints;                           *)
(*   engine  the engine and builtin holders outside the Vm (modules,       *)
(*           session vars, the queued and hosted host call maps, the       *)
(*           realm's TypedProtos, the mathnum intern table);               *)
(*   locals  the Go locals of each native on the Go stack, one set per     *)
(*           nested native (nativeDepth = Len(locals)); a root scan cannot *)
(*           see them;                                                     *)
(*   heap    each live slot's own references (Proto, Props, Items,         *)
(*           Payload, rope children).                                      *)
(*                                                                         *)
(* Modeled callers: allocation in JS and in natives (Vm.newObject), the    *)
(* program copying and dropping references, a native entering, reading a   *)
(* field into a local, storing a local, and returning a value              *)
(* (v.nativeDepth++ and -- in vm/exec.go), the engine keeping and          *)
(* releasing a value, the collection at the fuel check safe point, and a   *)
(* sweep step. Left out: Clone and snapshots, which run only on a VM that  *)
(* is not running, and weak tables, kept strong in the first cut.          *)
(*                                                                         *)
(* The guards the design relies on are constants so each mutant flips one. *)
(***************************************************************************)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS N, MaxDepth

\* Collect only when no native is on the Go stack (nativeDepth == 0).
GateOnNative == TRUE
\* The root scan visits the engine and builtin holders.
RootEngine == TRUE
\* A slot allocated while sweeping is marked, so the sweep keeps it.
AllocBlack == TRUE

Slots == 1..N

VARIABLES free, heap, roots, engine, locals, phase, marked, unswept

vars == <<free, heap, roots, engine, locals, phase, marked, unswept>>

RECURSIVE Closure(_)
\* Closure(T) is every slot reachable from T through heap references.
Closure(T) ==
  LET U == T \cup UNION {heap[t] : t \in T}
  IN IF U = T THEN T ELSE Closure(U)

LocalSet == UNION {locals[i] : i \in 1..Len(locals)}
Holders == roots \cup engine \cup LocalSet
Live == Closure(Holders)
Depth == Len(locals)

\* The roots a collection scans: the Vm fields and, when rooted, the engine
\* holders. A native's Go locals are invisible to any scan.
ScanRoots == roots \cup (IF RootEngine THEN engine ELSE {})

TypeOK ==
  /\ free \subseteq Slots
  /\ heap \in [Slots -> SUBSET Slots]
  /\ roots \subseteq Slots /\ engine \subseteq Slots
  /\ Depth \in 0..MaxDepth
  /\ phase \in {"run", "sweep"}
  /\ marked \subseteq Slots /\ unswept \subseteq Slots

\* Soundness: no slot any holder can reach is free, so a reused number
\* never turns a held reference into a different object.
Sound == Live \cap free = {}

Init ==
  /\ free = Slots
  /\ heap = [s \in Slots |-> {}]
  /\ roots = {} /\ engine = {} /\ locals = <<>>
  /\ phase = "run" /\ marked = {} /\ unswept = {}

\* Put a reference in the innermost holder: the native's locals when a
\* native runs, else the VM's roots.
Hold(s) ==
  IF Depth > 0
  THEN /\ locals' = [locals EXCEPT ![Depth] = @ \cup {s}] /\ UNCHANGED roots
  ELSE /\ roots' = roots \cup {s} /\ UNCHANGED locals

\* Vm.newObject: take a free slot; while sweeping, mark it.
Alloc ==
  \E s \in free :
    /\ free' = free \ {s}
    /\ heap' = [heap EXCEPT ![s] = {}]
    /\ marked' = IF phase = "sweep" /\ AllocBlack THEN marked \cup {s} ELSE marked
    /\ Hold(s)
    /\ UNCHANGED <<engine, phase, unswept>>

\* The program stores a reachable reference into a reachable object.
Store ==
  \E a, b \in Live :
    /\ heap' = [heap EXCEPT ![a] = @ \cup {b}]
    /\ UNCHANGED <<free, roots, engine, locals, phase, marked, unswept>>

\* The program copies a reachable reference into a VM root.
CopyToRoot ==
  \E s \in Live :
    /\ roots' = roots \cup {s}
    /\ UNCHANGED <<free, heap, engine, locals, phase, marked, unswept>>

\* The program drops a reference from a root or an object.
DropRoot ==
  \E s \in roots :
    /\ roots' = roots \ {s}
    /\ UNCHANGED <<free, heap, engine, locals, phase, marked, unswept>>

DropField ==
  \E a \in Slots : \E b \in heap[a] :
    /\ heap' = [heap EXCEPT ![a] = @ \ {b}]
    /\ UNCHANGED <<free, roots, engine, locals, phase, marked, unswept>>

\* v.nativeDepth++: a native starts with one argument in its locals.
EnterNative ==
  /\ Depth < MaxDepth
  /\ \E s \in Live :
       locals' = Append(locals, {s})
  /\ UNCHANGED <<free, heap, roots, engine, phase, marked, unswept>>

\* A native reads a field of an object it holds into a local.
NativeLoad ==
  /\ Depth > 0
  /\ \E a \in locals[Depth] : \E b \in heap[a] :
       locals' = [locals EXCEPT ![Depth] = @ \cup {b}]
  /\ UNCHANGED <<free, heap, roots, engine, phase, marked, unswept>>

\* A native drops a local.
NativeDrop ==
  /\ Depth > 0
  /\ \E s \in locals[Depth] :
       locals' = [locals EXCEPT ![Depth] = @ \ {s}]
  /\ UNCHANGED <<free, heap, roots, engine, phase, marked, unswept>>

\* v.nativeDepth--: the native returns one of its locals, or nothing, to
\* the holder below it.
ExitNative ==
  /\ Depth > 0
  /\ \E ret \in {{}} \cup {{s} : s \in locals[Depth]} :
       LET rest == SubSeq(locals, 1, Depth - 1)
       IN IF Depth > 1
          THEN /\ locals' = [rest EXCEPT ![Depth - 1] = @ \cup ret]
               /\ UNCHANGED roots
          ELSE /\ locals' = rest
               /\ roots' = roots \cup ret
  /\ UNCHANGED <<free, heap, engine, phase, marked, unswept>>

\* The engine keeps a reachable value (a module namespace, a host call's
\* promise, a hosted function) and later releases it.
EngineKeep ==
  \E s \in Live :
    /\ engine' = engine \cup {s}
    /\ UNCHANGED <<free, heap, roots, locals, phase, marked, unswept>>

EngineRelease ==
  \E s \in engine :
    /\ engine' = engine \ {s}
    /\ UNCHANGED <<free, heap, roots, locals, phase, marked, unswept>>

\* The fuel check safe point runs a requested collection: mark everything
\* reachable from the scanned roots in one step, then sweep lazily.
Collect ==
  /\ phase = "run"
  /\ GateOnNative => Depth = 0
  /\ marked' = Closure(ScanRoots)
  /\ unswept' = Slots
  /\ phase' = "sweep"
  /\ UNCHANGED <<free, heap, roots, engine, locals>>

\* The allocator sweeps one slot of the arena, walking every index as the
\* code does: a free slot is skipped, an unmarked one is freed and its
\* references cleared so Go can reclaim what they point at. The walk cannot
\* tell a slot freed before the mark from one reused since, so a slot
\* allocated while sweeping must be marked.
SweepStep ==
  /\ phase = "sweep"
  /\ \E s \in unswept :
       /\ unswept' = unswept \ {s}
       /\ IF s \in marked \/ s \in free
          THEN UNCHANGED <<free, heap>>
          ELSE /\ free' = free \cup {s}
               /\ heap' = [heap EXCEPT ![s] = {}]
  /\ UNCHANGED <<roots, engine, locals, phase, marked>>

SweepDone ==
  /\ phase = "sweep" /\ unswept = {}
  /\ phase' = "run" /\ marked' = {}
  /\ UNCHANGED <<free, heap, roots, engine, locals, unswept>>

Next ==
  \/ Alloc \/ Store \/ CopyToRoot \/ DropRoot \/ DropField
  \/ EnterNative \/ NativeLoad \/ NativeDrop \/ ExitNative
  \/ EngineKeep \/ EngineRelease
  \/ Collect \/ SweepStep \/ SweepDone

Spec == Init /\ [][Next]_vars

=============================================================================
