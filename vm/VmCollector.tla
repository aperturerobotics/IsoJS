---------------------------- MODULE VmCollector ----------------------------
(***************************************************************************)
(* The VM collector of discuss/2026/12/20261216-isojs-vm-collector.org as  *)
(* built in vm/collect.go: a stop the world mark at a safe point, then an  *)
(* eager sweep in the same step, at the native depth a host entry inside   *)
(* HostSafe declared safe (gcState.safe).                                  *)
(*                                                                         *)
(* A slot is an object or string slot of vm.Heap or vm.Strings, or a       *)
(* closure cell of Vm.Cells, named by number (Id, StrID, cell index). A    *)
(* cell is named by the local slot of the frame that made it (kindCell),   *)
(* by a frame's Upvals or by a closure's. The holders that can name a slot *)
(* are:                                                                    *)
(*   roots   the Vm fields the root scan visits: Stack, Frames,            *)
(*           Globals, Consts, templates, Jobs (pending and running),       *)
(*           Inbox, Coroutines, driveUntil, held, extraRoots, Realm;       *)
(*           the BigInt intern tables are weak, pruned after each mark;    *)
(*   engine  the engine and builtin holders outside the Vm that AddRoots   *)
(*           reports (modules, session vars, host call maps);              *)
(*   stack   the Go frames between the host and the interpreter, each     *)
(*           with Go locals a root scan cannot see:                        *)
(*             host    the host's own code, the bottom frame, or a hook    *)
(*                     (OnLaunch from a budget check or a native's spend, *)
(*                     OnSettle from the drive loop);                      *)
(*             unsafe  a HostUnsafe body;                                  *)
(*             native  a native function (v.nativeDepth++);                *)
(*             op      an opcode handler or native resuming a generator    *)
(*                     (resumeGenerator), which keeps the native depth;    *)
(*   heap    each live slot's own references;                              *)
(*   weak    a WeakMap entry <<table, key, value>>, which reaches its value *)
(*           only while its table and its key are both reached (a WeakSet's *)
(*           has no value). One entry at a time bounds the model.          *)
(*   ref     a WeakRef <<ref, target>>, which reaches nothing: the program  *)
(*           may read the target from it as long as it is there. The       *)
(*           unregister token of a FinalizationRegistry is held the same   *)
(*           way; the values its callback receives are heap references.    *)
(*           That the job which read a target keeps it is left out, since  *)
(*           it only marks more.                                           *)
(*                                                                         *)
(* The host's promise in HostSafe is an assumption: while host is set, a   *)
(* host frame calls into the VM only when no host frame holds a local.     *)
(* Inside HostUnsafe it may hold them. Left out: Clone and snapshots, which *)
(* run only on a VM that is not running, ruin mode, which differs from the *)
(* sweep only in what a freed slot reads as, and the allocation trigger,   *)
(* since a safe point may collect at any time.                             *)
(*                                                                         *)
(* The guards the design relies on are constants so each mutant flips one. *)
(***************************************************************************)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS N, MaxFrames

\* Collect only at the declared safe depth (safePoint).
GateOnSafe == TRUE
\* The root scan visits the engine holders.
RootEngine == TRUE
\* A host entry declares a safe depth only at native depth zero (Call and
\* enterSafe test nativeDepth == 0).
SafeOnlyFromHost == TRUE
\* HostUnsafe and a generator resume withdraw the safe depth an entry in
\* progress declared (holdLocals).
HoldClearsSafe == TRUE
\* No host entry declares a safe depth while a frame holds its locals
\* across a nested run (gcState.held).
HeldBlocksEntry == TRUE
\* The mark follows a weak entry whose table and key it reached (weakTable).
MarkWeakValues == TRUE
\* A collection drops the weak entries whose key or table it missed
\* (pruneWeak).
PruneWeak == TRUE
\* A collection clears the WeakRefs whose target it missed (pruneWeak).
PruneRefs == TRUE

Slots == 1..N
HostKinds == {"host", "unsafe"}

VARIABLES free, heap, weak, ref, roots, engine, stack, inVM, host, safe

vars == <<free, heap, weak, ref, roots, engine, stack, inVM, host, safe>>

\* WeakValues(T) is the values of the weak entries T holds the table and key of.
WeakValues(T) == {e[3] : e \in {w \in weak : w[1] \in T /\ w[2] \in T}}

RECURSIVE Closure(_)
\* Closure(T) is every slot the program can reach from T.
Closure(T) ==
  LET U == T \cup (UNION {heap[t] : t \in T}) \cup WeakValues(T)
  IN IF U = T THEN T ELSE Closure(U)

RECURSIVE Mark(_)
\* Mark(T) is every slot the collector marks from T.
Mark(T) ==
  LET U == T \cup (UNION {heap[t] : t \in T})
             \cup (IF MarkWeakValues THEN WeakValues(T) ELSE {})
  IN IF U = T THEN T ELSE Mark(U)

Top == stack[Len(stack)]
Pop == SubSeq(stack, 1, Len(stack) - 1)
LocalSet == UNION {stack[i].locals : i \in 1..Len(stack)}
Holders == roots \cup engine \cup LocalSet
Live == Closure(Holders)
Depth == Cardinality({i \in 1..Len(stack) : stack[i].kind = "native"})
\* gcState.held: the unsafe and op frames in progress.
Held == Cardinality({i \in 1..Len(stack) : stack[i].kind \in {"unsafe", "op"}})

\* A frame of kind k holding ls; ret is the safe depth to restore when the
\* VM call it made returns or, for unsafe and op, when it ends; vm is
\* whether a hook returns to the interpreter rather than to a native.
Frame(k, ls, ret, vm) == [kind |-> k, locals |-> ls, ret |-> ret, vm |-> vm]

\* The roots a collection scans. Go locals are invisible to any scan.
ScanRoots == roots \cup (IF RootEngine THEN engine ELSE {})

TypeOK ==
  /\ free \subseteq Slots
  /\ heap \in [Slots -> SUBSET Slots]
  /\ weak \subseteq (Slots \X Slots \X Slots)
  /\ ref \subseteq (Slots \X Slots)
  /\ roots \subseteq Slots /\ engine \subseteq Slots
  /\ Len(stack) \in 1..MaxFrames
  /\ inVM \in BOOLEAN /\ host \in BOOLEAN
  /\ safe \in 0..MaxFrames

\* Soundness: no slot any holder can reach is free, so a reused number
\* never turns a held reference into a different object.
Sound == Live \cap free = {}

\* The host runs with or without HostSafe around its whole session.
Init ==
  /\ free = Slots
  /\ heap = [s \in Slots |-> {}] /\ weak = {} /\ ref = {}
  /\ roots = {} /\ engine = {}
  /\ stack = <<Frame("host", {}, 0, FALSE)>>
  /\ inVM = FALSE /\ host \in BOOLEAN /\ safe = 0

SetTopLocals(ls) == stack' = [stack EXCEPT ![Len(stack)].locals = ls]

(* Go code on top of the stack runs while inVM is false. *)

\* The Go code allocates (Vm.NewObject) or reads a reachable value into a
\* local, or drops one.
GoAlloc ==
  /\ ~inVM
  /\ \E s \in free :
       /\ free' = free \ {s}
       /\ heap' = [heap EXCEPT ![s] = {}]
       /\ SetTopLocals(Top.locals \cup {s})
  /\ UNCHANGED <<weak, ref, roots, engine, inVM, host, safe>>

GoTake ==
  /\ ~inVM
  /\ \E s \in Live : SetTopLocals(Top.locals \cup {s})
  /\ UNCHANGED <<weak, ref, free, heap, roots, engine, inVM, host, safe>>

GoDrop ==
  /\ ~inVM
  /\ \E s \in Top.locals : SetTopLocals(Top.locals \ {s})
  /\ UNCHANGED <<weak, ref, free, heap, roots, engine, inVM, host, safe>>

\* The Go code calls into the VM: Call, Drive, DriveUntil, RunJobs or
\* RunJobsUntil from the host, or a callback from a native. A host entry
\* inside HostSafe at native depth zero declares the VM's depth safe.
CallIn ==
  /\ ~inVM
  /\ (host /\ Top.kind \in HostKinds) =>
       \A i \in 1..Len(stack) : stack[i].kind \in HostKinds => stack[i].locals = {}
  /\ stack' = [stack EXCEPT ![Len(stack)].ret = safe]
  /\ safe' = IF host /\ (Depth = 0 \/ ~SafeOnlyFromHost) /\ (Held = 0 \/ ~HeldBlocksEntry)
             THEN Depth + 1 ELSE safe
  /\ inVM' = TRUE
  /\ UNCHANGED <<weak, ref, free, heap, roots, engine, host>>

\* The VM call returns a reachable value, or nothing, to the Go code that
\* made it, and the entry's safe depth is restored.
CallReturn ==
  /\ inVM /\ Top.kind /= "op"
  /\ \E ret \in {{}} \cup {{s} : s \in Live} :
       stack' = [stack EXCEPT ![Len(stack)].locals = @ \cup ret]
  /\ safe' = Top.ret
  /\ inVM' = FALSE
  /\ UNCHANGED <<weak, ref, free, heap, roots, engine, host>>

\* HostUnsafe: a host frame runs a body that may keep locals across calls
\* into the VM.
UnsafeEnter ==
  /\ ~inVM /\ Top.kind \in HostKinds /\ Len(stack) < MaxFrames
  /\ stack' = Append(stack, Frame("unsafe", {}, safe, FALSE))
  /\ safe' = IF HoldClearsSafe THEN 0 ELSE safe
  /\ UNCHANGED <<weak, ref, free, heap, roots, engine, inVM, host>>

UnsafeExit ==
  /\ ~inVM /\ Top.kind = "unsafe"
  /\ stack' = Pop
  /\ safe' = Top.ret
  /\ UNCHANGED <<weak, ref, free, heap, roots, engine, inVM, host>>

\* A native returns a local or nothing to the interpreter's stack.
NativeReturn ==
  /\ ~inVM /\ Top.kind = "native"
  /\ \E ret \in {{}} \cup {{s} : s \in Top.locals} : roots' = roots \cup ret
  /\ stack' = Pop
  /\ inVM' = TRUE
  /\ UNCHANGED <<weak, ref, free, heap, engine, host, safe>>

\* A hook returns to the interpreter or native that called it.
HookReturn ==
  /\ ~inVM /\ Top.kind = "host" /\ Len(stack) > 1
  /\ stack' = Pop
  /\ inVM' = Top.vm
  /\ UNCHANGED <<weak, ref, free, heap, roots, engine, host, safe>>

(* The interpreter runs while inVM is true. *)

\* The program allocates into a root, copies a reference into a root or
\* an object, and drops one from either.
Alloc ==
  /\ inVM
  /\ \E s \in free :
       /\ free' = free \ {s}
       /\ heap' = [heap EXCEPT ![s] = {}]
       /\ roots' = roots \cup {s}
  /\ UNCHANGED <<weak, ref, engine, stack, inVM, host, safe>>

Store ==
  /\ inVM
  /\ \E a, b \in Live : heap' = [heap EXCEPT ![a] = @ \cup {b}]
  /\ UNCHANGED <<weak, ref, free, roots, engine, stack, inVM, host, safe>>

CopyToRoot ==
  /\ inVM
  /\ \E s \in Live : roots' = roots \cup {s}
  /\ UNCHANGED <<weak, ref, free, heap, engine, stack, inVM, host, safe>>

DropRoot ==
  /\ \E s \in roots : roots' = roots \ {s}
  /\ UNCHANGED <<weak, ref, free, heap, engine, stack, inVM, host, safe>>

DropField ==
  /\ \E a \in Slots : \E b \in heap[a] : heap' = [heap EXCEPT ![a] = @ \ {b}]
  /\ UNCHANGED <<weak, ref, free, roots, engine, stack, inVM, host, safe>>

\* The program stores a WeakMap entry or deletes one.
WeakStore ==
  /\ inVM /\ weak = {}
  /\ \E t, k, x \in Live : weak' = {<<t, k, x>>}
  /\ UNCHANGED <<ref, free, heap, roots, engine, stack, inVM, host, safe>>

WeakDelete ==
  /\ weak /= {} /\ weak' = {}
  /\ UNCHANGED <<ref, free, heap, roots, engine, stack, inVM, host, safe>>

\* The program makes a WeakRef, reads its target into a root, or drops it.
RefStore ==
  /\ inVM /\ ref = {}
  /\ \E r, t \in Live : ref' = {<<r, t>>}
  /\ UNCHANGED <<weak, free, heap, roots, engine, stack, inVM, host, safe>>

RefRead ==
  /\ inVM
  /\ \E p \in ref : p[1] \in Live /\ roots' = roots \cup {p[2]}
  /\ UNCHANGED <<weak, ref, free, heap, engine, stack, inVM, host, safe>>

RefDrop ==
  /\ ref /= {} /\ ref' = {}
  /\ UNCHANGED <<weak, free, heap, roots, engine, stack, inVM, host, safe>>

\* The interpreter calls a native with one argument in its locals.
CallNative ==
  /\ inVM /\ Len(stack) < MaxFrames
  /\ \E s \in Live : stack' = Append(stack, Frame("native", {s}, 0, FALSE))
  /\ inVM' = FALSE
  /\ UNCHANGED <<weak, ref, free, heap, roots, engine, host, safe>>

\* The VM calls a host hook: the interpreter at a budget check or in the
\* drive loop, at any depth, or a native through spend.
CallHook ==
  /\ inVM \/ Top.kind = "native"
  /\ Len(stack) < MaxFrames
  /\ stack' = Append(stack, Frame("host", {}, 0, inVM))
  /\ inVM' = FALSE
  /\ UNCHANGED <<weak, ref, free, heap, roots, engine, host, safe>>

\* Go code holding a value in a local resumes a generator, a nested run at
\* the same native depth, then pushes what it held when the run returns.
Resume ==
  /\ inVM /\ Len(stack) < MaxFrames
  /\ \E s \in Live : stack' = Append(stack, Frame("op", {s}, safe, FALSE))
  /\ safe' = IF HoldClearsSafe THEN 0 ELSE safe
  /\ UNCHANGED <<weak, ref, free, heap, roots, engine, inVM, host>>

ResumeReturn ==
  /\ inVM /\ Top.kind = "op"
  /\ roots' = roots \cup Top.locals
  /\ stack' = Pop
  /\ safe' = Top.ret
  /\ UNCHANGED <<weak, ref, free, heap, engine, inVM, host>>

\* The engine keeps a reachable value and later releases it.
EngineKeep ==
  \E s \in Live :
    /\ engine' = engine \cup {s}
    /\ UNCHANGED <<weak, ref, free, heap, roots, stack, inVM, host, safe>>

EngineRelease ==
  \E s \in engine :
    /\ engine' = engine \ {s}
    /\ UNCHANGED <<weak, ref, free, heap, roots, stack, inVM, host, safe>>

\* A safe point (a back-edge, the drive loop's top or RunJobs' loop) runs a
\* collection at the declared depth: mark from the scanned roots, then free
\* and clear every slot the mark missed, all in one step.
Collect ==
  /\ inVM
  /\ GateOnSafe => (safe /= 0 /\ Depth + 1 = safe)
  /\ LET marked == Mark(ScanRoots)
     IN /\ free' = free \cup (Slots \ marked)
        /\ heap' = [s \in Slots |-> IF s \in marked THEN heap[s] ELSE {}]
        /\ weak' = IF PruneWeak
                   THEN {e \in weak : e[1] \in marked /\ e[2] \in marked}
                   ELSE weak
        /\ ref' = {p \in ref : p[1] \in marked /\ (p[2] \in marked \/ ~PruneRefs)}
  /\ UNCHANGED <<roots, engine, stack, inVM, host, safe>>

Next ==
  \/ GoAlloc \/ GoTake \/ GoDrop \/ CallIn \/ CallReturn
  \/ UnsafeEnter \/ UnsafeExit \/ NativeReturn \/ HookReturn
  \/ Alloc \/ Store \/ WeakStore \/ WeakDelete
  \/ RefStore \/ RefRead \/ RefDrop \/ CopyToRoot \/ DropRoot \/ DropField
  \/ CallNative \/ CallHook \/ Resume \/ ResumeReturn
  \/ EngineKeep \/ EngineRelease \/ Collect

Spec == Init /\ [][Next]_vars

=============================================================================
