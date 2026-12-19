package vm

import "testing"

// TestMarkHotLoops checks that only loop back edges, for loops and backward
// jumps, whose whole body runs in runHot carry LoopHot.
func TestMarkHotLoops(t *testing.T) {
	code := []Op{
		{Code: OpGetLocal},
		{Code: OpRemI},
		{Code: OpSetLocalPop},
		{Code: OpForLoopLt, C: 0},
		{Code: OpGetLocal},
		{Code: OpCall},
		{Code: OpPop},
		{Code: OpForLoopLt, C: 4},
		{Code: OpForLoopLt, C: 9},
		{Code: OpGetLocal},
		{Code: OpJumpUnlessI, A: 14},
		{Code: OpIncLocal},
		{Code: OpJump, A: 9},
		{Code: OpForLoopLe, C: 9},
		{Code: OpJump, A: 16},
		{Code: OpGetLocal},
		{Code: OpJumpIfTrue, A: 18},
		{Code: OpJump, A: 15},
		{Code: OpGetPropLocal},
		{Code: OpArithLocalL, Arith: ArithLt},
		{Code: OpJumpIfFalse, A: 24},
		{Code: OpGetLocal2},
		{Code: OpGetElem},
		{Code: OpJump, A: 18},
		{Code: OpArithLocalL, Arith: ArithLt},
		{Code: OpJumpIfFalse, A: 30},
		{Code: OpCall},
		{Code: OpArithLocalL, Arith: ArithAdd},
		{Code: OpJumpIfFalse, A: 30},
		{Code: OpJump, A: 24},
		{Code: OpArithLocalL, Arith: ArithAdd},
		{Code: OpJumpIfFalse, A: 33},
		{Code: OpJump, A: 30},
		{Code: OpGetLocal2},
		{Code: OpWriteKey},
		{Code: OpDup2},
		{Code: OpGetElem},
		{Code: OpGetLocal},
		{Code: OpAdd},
		{Code: OpSetElem},
		{Code: OpPop},
		{Code: OpGetLocal},
		{Code: OpGetProp},
		{Code: OpSetProp, C: 1},
		{Code: OpSetElemDrop},
		{Code: OpJump, A: 33},
		{Code: OpSetLocalPop},
		{Code: OpConst},
		{Code: OpIterNext, B: 46, Flags: IterNextLoop},
		{Code: OpIterNext, B: 46},
		{Code: OpCall},
		{Code: OpIterNext, B: 50, Flags: IterNextLoop},
	}
	MarkHotLoops(code)
	for i, want := range map[int]bool{3: true, 7: false, 8: false, 12: true, 13: true, 14: false, 17: true, 23: true, 29: false, 32: true, 45: true} {
		if got := code[i].Flags&LoopHot != 0; got != want {
			t.Errorf("op %d: LoopHot %v, want %v", i, got, want)
		}
	}

	// A for-of back edge takes IterLoopHot, as its IterNextLoop flag
	// shares LoopHot's bit; a non-loop step is never marked.
	for i, want := range map[int]bool{48: true, 49: false, 51: false} {
		if got := code[i].Flags&IterLoopHot != 0; got != want {
			t.Errorf("op %d: IterLoopHot %v, want %v", i, got, want)
		}
	}

	// Only the hot loop's comparison fuses with its jump, taking its target.
	if op := code[19]; op.Code != OpArithLocalLJump || op.B != 24 || code[20].Code != OpJumpIfFalse {
		t.Errorf("hot test pair: %+v %+v", op, code[20])
	}
	if code[24].Code != OpArithLocalL || code[27].Code != OpArithLocalL || code[30].Code != OpArithLocalL {
		t.Errorf("cold or arithmetic test pairs fused: %+v %+v %+v", code[24], code[27], code[30])
	}
}

// TestMarkHotLoopsSkipsUnwalkedWalk checks that a loop body holding an
// array literal pattern is hot when its only cold opcodes lie in the generic
// walk its OpJumpIfUnwalked guards, and stays cold when the guard's target
// lacks the jump that skips that walk.
func TestMarkHotLoopsSkipsUnwalkedWalk(t *testing.T) {
	// for (...) { if (a[i] > a[i + 1]) [a[i], a[i + 1]] = [a[i + 1], a[i]] }
	// as the compiler lays it out, with the walk at 9 through 13.
	code := func(skip OpCode) []Op {
		return []Op{
			{Code: OpGetLocal2},
			{Code: OpGetElem},
			{Code: OpGetElemLocalOff},
			{Code: OpJumpUnless, A: 14},
			{Code: OpGetElemLocalOff},
			{Code: OpJumpIfUnwalked, A: 9},
			{Code: OpSetLocal},
			{Code: OpSetElemDrop},
			{Code: skip, A: 14},
			{Code: OpNewArray, A: 2},
			{Code: OpGetIter, Flags: iterDestructure},
			{Code: OpIterStep},
			{Code: OpSetElemDrop},
			{Code: OpIterClose},
			{Code: OpAddLocalI},
			{Code: OpJump, A: 0},
		}
	}
	hot := code(OpJump)
	MarkHotLoops(hot)
	if hot[15].Flags&LoopHot == 0 {
		t.Errorf("loop with a guarded walk not marked hot")
	}

	// Without the skipping jump the walk's extent is unknown, so its
	// OpNewArray keeps the loop cold.
	cold := code(OpPop)
	MarkHotLoops(cold)
	if cold[15].Flags&LoopHot != 0 {
		t.Errorf("loop without the skipping jump marked hot")
	}
}

// TestHotNestedForOf checks that a nested for-of over plain arrays, which
// MarkHotLoops keeps whole in runHot (its try blocks, opens, entry steps and
// close guards included), sums the same and spends the same steps as in
// runFrames, both run to the end and stopped by a step limit mid loop.
func TestHotNestedForOf(t *testing.T) {
	// s = 0; for (row of [[1, 2, 3], [4, 5], [], [6]]) for (x of row) s += x
	// with locals s 0, row 1, the outer record 2 and 3, the inner record 4
	// and 5, x 6 and a caught error 7.
	code := func() []Op {
		return []Op{
			{Code: OpInt, Imm: 0}, {Code: OpSetLocalPop, A: 0},
			{Code: OpInt, Imm: 1}, {Code: OpInt, Imm: 2}, {Code: OpInt, Imm: 3}, {Code: OpNewArray, A: 3},
			{Code: OpInt, Imm: 4}, {Code: OpInt, Imm: 5}, {Code: OpNewArray, A: 2},
			{Code: OpNewArray, A: 0}, {Code: OpInt, Imm: 6}, {Code: OpNewArray, A: 1},
			{Code: OpNewArray, A: 4},
			{Code: OpGetIter, A: 2},
			{Code: OpPushFinally, A: 35},
			{Code: OpIterNext, A: 2, B: 33},
			{Code: OpSetLocal, A: 1},
			{Code: OpGetIter, A: 4},
			{Code: OpPushFinally, A: 28},
			{Code: OpIterNext, A: 4, B: 26},
			{Code: OpSetLocalPop, A: 6},
			{Code: OpGetLocal, A: 0}, {Code: OpGetLocal, A: 6}, {Code: OpAdd}, {Code: OpSetLocalPop, A: 0},
			{Code: OpIterNext, A: 4, B: 20, Flags: IterNextLoop},
			{Code: OpPopTry},
			{Code: OpJump, A: 32},
			{Code: OpSetLocalPop, A: 7}, {Code: OpIterCloseQuiet, A: 4}, {Code: OpGetLocal, A: 7}, {Code: OpThrow},
			{Code: OpIterNext, A: 2, B: 16, Flags: IterNextLoop},
			{Code: OpPopTry},
			{Code: OpJump, A: 39},
			{Code: OpSetLocalPop, A: 7}, {Code: OpIterCloseQuiet, A: 2}, {Code: OpGetLocal, A: 7}, {Code: OpThrow},
			{Code: OpGetLocal, A: 0}, {Code: OpReturn},
		}
	}
	hot := code()
	MarkHotLoops(hot)
	if hot[25].Flags&IterLoopHot == 0 || hot[32].Flags&IterLoopHot == 0 {
		t.Fatalf("nested for-of not marked hot: %+v %+v", hot[25], hot[32])
	}

	// Run each to the end, then under a step limit that ends inside it.
	for _, limit := range []uint64{0, 6} {
		var sums [2]Value
		var used [2]uint64
		for i, c := range [][]Op{code(), hot} {
			lim := Limits{}
			if limit != 0 {
				lim.MaxSteps = &limit
			}
			v := New(RunHost{}, lim, NewStrings())
			r := exec(v, c, 8)
			if !r.IsErr {
				sums[i] = r.Value
			}
			used[i] = v.stepsUsed()
		}
		if sums[0] != sums[1] || used[0] != used[1] {
			t.Errorf("limit %d: runFrames %+v in %d steps, runHot %+v in %d", limit, sums[0], used[0], sums[1], used[1])
		}
		if limit == 0 && sums[1].Num != 21 {
			t.Errorf("sum %+v, want 21", sums[1])
		}
	}
}

// TestHotOpsDense checks that the opcodes runHot's jump table runs are
// numbered without a wide gap, so the table reaches them all; one past a gap
// walks a compare tree on every dispatch. It skips OpSetLocalPop, which runHot
// tests before its switch, and the nestedHotOp opcodes its second switch runs.
// On amd64 with Go 1.27, gaps of 11 and 15 stayed inside the table and one of
// 30 ended it.
func TestHotOpsDense(t *testing.T) {
	prev := -1
	for c := range 256 {
		if op := OpCode(c); !hotOp(op) || op == OpSetLocalPop || nestedHotOp(op) {
			continue
		}
		if prev >= 0 && c-prev > 16 {
			t.Errorf("hot opcode %d follows hot opcode %d by more than 16", c, prev)
		}
		prev = c
	}
}

// TestSetStackLen checks that setStackLen changes exactly the length of
// v.Stack, as v.Stack = v.Stack[:n] does, keeping the array and capacity:
// it fails if the runtime's slice layout stops matching sliceHeader.
func TestSetStackLen(t *testing.T) {
	v := &Vm{Stack: make([]Value, 3, 10)}
	v.Stack[1] = Value{Kind: KindNum, Num: 7}
	data, capacity := &v.Stack[:1][0], cap(v.Stack)

	for _, n := range []int{0, 2, 10, 5} {
		v.setStackLen(n)
		if len(v.Stack) != n || cap(v.Stack) != capacity {
			t.Fatalf("setStackLen(%d): len %d cap %d", n, len(v.Stack), cap(v.Stack))
		}
		if n > 0 && &v.Stack[0] != data {
			t.Fatalf("setStackLen(%d) moved the array", n)
		}
	}
	if v.Stack[1].Num != 7 {
		t.Fatalf("element 1 = %v, want 7", v.Stack[1].Num)
	}
}
