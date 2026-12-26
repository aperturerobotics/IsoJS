package bytecode

// Compact binary serialization ("PSBC" format) for compiled modules.
//
// PSBC blobs are host-trusted precompiled artifacts (for example embedded in a
// binary or stored in a host-controlled cache). Decoding verifies a 64-bit
// payload checksum and structurally validates every length, tag, index, slot,
// and jump target, so corrupted, truncated, or wrong-build blobs produce a
// *DecodeError instead of a panic or an oversized allocation. Executing forged
// bytecode can still misbehave at run time, so untrusted JavaScript must always
// be compiled from source.
//
// Layout:
//   - Header (28 bytes): magic "PSBC", uint32 LE format version, uint64 LE
//     build fingerprint, uint32 LE payload length, uint64 LE FNV-1a checksum of
//     the payload that follows the header.
//   - ModuleSource: name, source text, flags byte, optional line offset.
//   - Delta ModuleStrings: the strings and atoms beyond the base image.
//   - Program: NamesConstructor, consts, BigInts, globals, templates, protos.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/big"
	"sync"
	"unicode/utf8"

	psstrings "github.com/aperturerobotics/isojs/strings"
	"github.com/aperturerobotics/isojs/value"
)

// Header layout.
const (
	// FormatVersion is the PSBC wire format version written to and required in the header.
	FormatVersion uint32 = 3

	magicLen          = 4
	offVersion        = magicLen
	offFingerprint    = offVersion + 4
	offPayloadLen     = offFingerprint + 8
	offChecksum       = offPayloadLen + 4
	headerLen         = offChecksum + 8
	initialEncodeSize = 256
)

// moduleMagic is the 4-byte magic prefix of every PSBC blob.
var moduleMagic = [magicLen]byte{'P', 'S', 'B', 'C'}

// Decoding limits.
const (
	// MaxLocals is the maximum number of locals in a single decoded prototype.
	MaxLocals uint32 = math.MaxUint16
	// MaxBigIntBits is the maximum magnitude bit width of a BigInt constant:
	// values lie in [-2^MaxBigIntBits, 2^MaxBigIntBits).
	MaxBigIntBits = (1 << 20) - 64
	// maxBigIntBytes is the largest little-endian magnitude accepted for a BigInt constant.
	maxBigIntBytes = MaxBigIntBits/8 + 1
	// maxStrings caps the total string and atom table size of a decoded module.
	maxStrings = 4_000_000
	// maxPrealloc caps up-front slice reservations driven by untrusted counts.
	maxPrealloc = 4096
	// minNewObjectProps and maxNewObjectProps bound the NewObject reservation cap,
	// which otherwise scales with the source length.
	minNewObjectProps = 64
	maxNewObjectProps = 65_536
)

// ModuleSource flag bits.
const (
	srcFlagTypeScript uint8 = 1 << 0
	srcFlagLineOffset uint8 = 1 << 1
	srcFlagsKnown           = srcFlagTypeScript | srcFlagLineOffset
)

// Constant pool tags.
const (
	constUndef uint8 = iota
	constNull
	constFalse
	constTrue
	constNum
	constStr
)

// BigInt sign tags.
const (
	bigZero uint8 = iota
	bigPositive
	bigNegative
)

// Optional-value tags shared by template cooked strings and source spans.
const (
	tagAbsent  uint8 = 0
	tagPresent uint8 = 1
)

// Capture tags.
const (
	captureTagCell  uint8 = 0
	captureTagUpval uint8 = 1
)

// FuncProto flag bits.
const (
	protoAsync uint8 = 1 << iota
	protoGenerator
	protoArrow
	protoProgram
	protoModuleEntry
	protoHome
	protoNeedsExtra
	protoImplicit
)

// Minimum encoded sizes used to bound untrusted counts against remaining input.
const (
	minBigIntBytes   = 2  // index + sign tag
	minTemplateBytes = 2  // cooked count + raw count
	minProtoBytes    = 10 // fixed scalar fields of a prototype
	minCaptureBytes  = 2  // tag + slot
	minOpBytes       = 2  // opcode tag + position delta
	minCalleeBytes   = 2  // pc + name length
	minSiteBytes     = 3  // pc + object offset + key offset
)

// Operand packing masks.
const (
	lowHalfMask       uint32 = 0xffff
	halfShift                = 16
	forLoopUnusedBits uint32 = 0xff00_ff00
	byteMask          uint32 = 0xff
	localStoreUnused  uint32 = 0xff00
	elemOffsetShift          = 24
)

// Opcode flag limits.
const (
	maxNameByKeyMode   uint8 = 2
	defineMethodFlags  uint8 = 0b1111
	getSuperFlags      uint8 = 0b11
	putSuperFlags      uint8 = 0b10
	delegateReqMask    uint8 = 0b11
	delegateFlagsKnown       = delegateReqMask | DelegateAsync | DelegateNoArg
	maxIterKind              = IterDelegate
	maxLocalOp               = LocalOpGetElem
	arithCount               = int(ArithLe) + 1
)

// Closure cell slot usage bits gathered during validation.
const (
	slotNewCell uint8 = 1 << iota
	slotNonCellWrite
	slotCellUse
)

// DecodeError describes why serialized module bytes could not be decoded:
// wrong magic or version, another build, checksum mismatch, or malformed or
// truncated bytecode.
type DecodeError struct {
	message string
}

// Message returns the human-readable reason decoding failed.
func (e *DecodeError) Message() string { return e.message }

// Error implements the error interface.
func (e *DecodeError) Error() string { return e.message }

// invalidf builds a DecodeError for malformed module bytes.
func invalidf(format string, args ...any) *DecodeError {
	return &DecodeError{message: "Invalid module bytes: " + fmt.Sprintf(format, args...)}
}

var (
	errUnexpectedEOF      = &DecodeError{message: "Invalid module bytes: unexpected end of input."}
	errVarintOverflow     = &DecodeError{message: "Invalid module bytes: varint u32 overflow."}
	errVarintUnterminated = &DecodeError{message: "Invalid module bytes: unterminated varint u32."}
	errCountExceeds       = &DecodeError{message: "Invalid module bytes: item count exceeds remaining input."}
	errInvalidUTF8        = &DecodeError{message: "Invalid module bytes: invalid UTF-8 string."}
)

// errEOF reports input that ends before a complete value was read.
func errEOF() *DecodeError { return errUnexpectedEOF }

// CompiledModuleFromBytes decodes and validates a PSBC blob.
func CompiledModuleFromBytes(data []byte) (*CompiledModule, *DecodeError) {
	return DecodeModule(data)
}

// ---------- build fingerprint ----------

const (
	fnvOffset uint64 = 0xcbf2_9ce4_8422_2325
	fnvPrime  uint64 = 0x0100_0000_01b3
)

// fingerprint is an FNV-1a style hasher for the build schema.
type fingerprint uint64

func (h *fingerprint) bytes(b []byte) {
	for _, c := range b {
		*h = fingerprint((uint64(*h) ^ uint64(c)) * fnvPrime)
	}
}

func (h *fingerprint) u64(n uint64) { *h = fingerprint((uint64(*h) ^ n) * fnvPrime) }

func (h *fingerprint) str(s string) {
	h.u64(uint64(len(s)))
	h.bytes([]byte(s))
}

// namedConst pairs a schema constant with its name for fingerprinting.
type namedConst struct {
	name string
	val  uint8
}

var localOpSchema = [...]namedConst{
	{"LocalOpAdd", LocalOpAdd}, {"LocalOpSub", LocalOpSub}, {"LocalOpMul", LocalOpMul},
	{"LocalOpDiv", LocalOpDiv}, {"LocalOpAddI", LocalOpAddI}, {"LocalOpSubI", LocalOpSubI},
	{"LocalOpSubImm", LocalOpSubImm}, {"LocalOpMulI", LocalOpMulI}, {"LocalOpDivI", LocalOpDivI},
	{"LocalOpGetElem", LocalOpGetElem},
}

var iterSchema = [...]namedConst{
	{"IterForOf", IterForOf}, {"IterForAwait", IterForAwait},
	{"IterDestructure", IterDestructure}, {"IterDelegate", IterDelegate},
}

var delegateSchema = [...]namedConst{
	{"ReqNext", ReqNext}, {"ReqReturn", ReqReturn}, {"ReqThrow", ReqThrow},
	{"DelegateAsync", DelegateAsync}, {"DelegateNoArg", DelegateNoArg},
	{"ClassBase", ClassBase}, {"ClassDerived", ClassDerived},
}

// arithNames lists every Arith tag in wire order.
var arithNames = [arithCount]string{"Add", "Sub", "Mul", "Div", "Lt", "Le"}

// formatFingerprint identifies this build's opcode schema, sub-opcode constants,
// and base string/atom image. Blobs produced under a different schema are rejected.
var formatFingerprint = sync.OnceValue(func() uint64 {
	// Hash the magic bytes and the format version.
	h := fingerprint(fnvOffset)
	h.bytes(moduleMagic[:])
	h.u64(uint64(FormatVersion))

	// Base strings and atoms that delta string tables are relative to.
	base := psstrings.BaseImage()
	bufs, atoms := base.Counts()
	h.u64(uint64(bufs))
	h.u64(uint64(atoms))
	for _, text := range base {
		h.str(text)
	}
	for a := range base {
		h.u64(uint64(a))
	}

	// Sub-opcode constants and opcode/arith schemas.
	h.u64(uint64(psstrings.SymLast))
	for _, group := range [][]namedConst{localOpSchema[:], iterSchema[:], delegateSchema[:]} {
		h.u64(uint64(len(group)))
		for _, c := range group {
			h.str(c.name)
			h.u64(uint64(c.val))
		}
	}
	h.u64(uint64(len(arithNames)))
	for i, name := range arithNames {
		h.u64(uint64(i))
		h.str(name)
	}
	h.u64(uint64(len(opSpecs)))
	for i, s := range opSpecs {
		h.u64(uint64(i))
		h.str(s.name)
		h.str(s.fields.String())
	}
	return uint64(h)
})

// payloadChecksum is the 64-bit FNV-1a hash of the payload.
func payloadChecksum(payload []byte) uint64 {
	h := fnvOffset
	for _, c := range payload {
		h = (h ^ uint64(c)) * fnvPrime
	}
	return h
}

// ---------- opcode wire shapes ----------

// opFields is the set of Op fields an opcode carries on the wire. Encoded
// fields are written in the order Tag, Flag, Imm, A, B.
type opFields uint8

const (
	// fTag carries Tag as a raw uint8 (flags, sub-opcodes, iterator kinds).
	fTag opFields = 1 << iota
	// fArith carries Tag as a validated Arith.
	fArith
	// fFlag carries Flag.
	fFlag
	// fImm carries the signed Imm immediate.
	fImm
	// fA carries A.
	fA
	// fB carries B.
	fB
	// fICB marks B as an inline cache slot: it is not encoded and is reassigned
	// by AssignICSlots after decoding.
	fICB
)

// Common shapes.
const (
	shapeUnit opFields = 0
	shapeA    opFields = fA
	shapeAB   opFields = fA | fB
	shapeImm  opFields = fImm
)

var opFieldNames = [...]string{"tag", "arith", "flag", "imm", "a", "b", "ic"}

// String renders the shape for the build fingerprint, e.g. "arith,imm,a".
func (f opFields) String() string {
	if f == shapeUnit {
		return "unit"
	}
	out := ""
	for i, name := range opFieldNames {
		if f&(1<<i) != 0 {
			if out != "" {
				out += ","
			}
			out += name
		}
	}
	return out
}

// opSpec describes one opcode's wire tag (its index in opSpecs), name, and shape.
type opSpec struct {
	kind   OpKind
	name   string
	fields opFields
}

// opKindCount is the number of defined OpKind values; it must track the last OpKind.
const opKindCount = int(OpAsyncClose) + 1

// opSpecs is the single source of truth for opcode encoding, decoding, and
// fingerprinting. The wire tag of each opcode is its index in this table.
var opSpecs = [...]opSpec{
	// Stack & constants
	{OpNop, "Nop", shapeUnit},
	{OpUndef, "Undef", shapeUnit},
	{OpNull, "Null", shapeUnit},
	{OpTrue, "True", shapeUnit},
	{OpFalse, "False", shapeUnit},
	{OpUninit, "Uninit", shapeUnit},
	{OpInt, "Int", shapeImm},
	{OpConst, "Const", shapeA},
	{OpPop, "Pop", shapeUnit},
	{OpDup, "Dup", shapeUnit},
	{OpDup2, "Dup2", shapeUnit},
	{OpSwap, "Swap", shapeUnit},
	{OpRot3, "Rot3", shapeUnit},
	{OpRot3Back, "Rot3Back", shapeUnit},
	// Locals, cells, upvalues, globals
	{OpGetLocal, "GetLocal", shapeA},
	{OpGetLocal2, "GetLocal2", shapeAB},
	{OpGetLocalChk, "GetLocalChk", shapeAB},
	{OpSetLocal, "SetLocal", shapeA},
	{OpNewCell, "NewCell", shapeA},
	{OpGetCell, "GetCell", shapeA},
	{OpGetCellChk, "GetCellChk", shapeAB},
	{OpSetCell, "SetCell", shapeA},
	{OpGetUpval, "GetUpval", shapeA},
	{OpGetUpvalChk, "GetUpvalChk", shapeAB},
	{OpSetUpval, "SetUpval", shapeA},
	{OpGetGlobal, "GetGlobal", shapeA},
	{OpTypeofGlobal, "TypeofGlobal", shapeA},
	// Arithmetic, bitwise, logical, comparison
	{OpAdd, "Add", shapeUnit},
	{OpSub, "Sub", shapeUnit},
	{OpMul, "Mul", shapeUnit},
	{OpDiv, "Div", shapeUnit},
	{OpMod, "Mod", shapeUnit},
	{OpPow, "Pow", shapeUnit},
	{OpBitAnd, "BitAnd", shapeUnit},
	{OpBitOr, "BitOr", shapeUnit},
	{OpBitXor, "BitXor", shapeUnit},
	{OpShl, "Shl", shapeUnit},
	{OpShr, "Shr", shapeUnit},
	{OpUShr, "UShr", shapeUnit},
	{OpEq, "Eq", shapeUnit},
	{OpNe, "Ne", shapeUnit},
	{OpStrictEq, "StrictEq", shapeUnit},
	{OpStrictNe, "StrictNe", shapeUnit},
	{OpLt, "Lt", shapeUnit},
	{OpLe, "Le", shapeUnit},
	{OpGt, "Gt", shapeUnit},
	{OpGe, "Ge", shapeUnit},
	{OpIn, "In", shapeUnit},
	{OpInstanceOf, "InstanceOf", shapeUnit},
	{OpNeg, "Neg", shapeUnit},
	{OpNot, "Not", shapeUnit},
	{OpBitNot, "BitNot", shapeUnit},
	{OpTypeof, "Typeof", shapeUnit},
	{OpToNumber, "ToNumber", shapeUnit},
	{OpToNumeric, "ToNumeric", shapeUnit},
	{OpToStr, "ToStr", shapeUnit},
	{OpToKey, "ToKey", shapeUnit},
	{OpInc, "Inc", shapeUnit},
	{OpDec, "Dec", shapeUnit},
	// Fused arithmetic, local, and loop instructions
	{OpAddI, "AddI", shapeImm},
	{OpSubI, "SubI", shapeImm},
	{OpMulI, "MulI", shapeImm},
	{OpDivI, "DivI", shapeImm},
	{OpArithI, "ArithI", fArith | fImm},
	{OpAddLocal, "AddLocal", shapeA},
	{OpAddLocalI, "AddLocalI", fImm | fA},
	{OpSubLocalI, "SubLocalI", fImm | fA},
	{OpIncLocal, "IncLocal", shapeA},
	{OpDecLocal, "DecLocal", shapeA},
	{OpArithLocalL, "ArithLocalL", fArith | fA},
	{OpArithLocalR, "ArithLocalR", fArith | fA},
	{OpArithLocals, "ArithLocals", fArith | shapeAB},
	{OpLocalStore, "LocalStore", fTag | fImm | shapeAB},
	{OpMulAddLocals, "MulAddLocals", fTag | shapeAB},
	{OpMulSubLocals, "MulSubLocals", fTag | shapeAB},
	{OpAddMulLocals, "AddMulLocals", fTag | shapeAB},
	{OpSubMulLocals, "SubMulLocals", fTag | shapeAB},
	{OpDot2Locals, "Dot2Locals", shapeAB},
	{OpGetElemLocalOff, "GetElemLocalOff", fImm | shapeAB},
	{OpPrepElemLocalOff, "PrepElemLocalOff", fImm | shapeAB},
	{OpSetElemLocalOff, "SetElemLocalOff", fImm | shapeAB},
	{OpForLoopLt, "ForLoopLt", shapeAB},
	{OpForLoopLe, "ForLoopLe", shapeAB},
	// Control flow & jumps
	{OpJump, "Jump", shapeA},
	{OpJumpIfFalse, "JumpIfFalse", shapeA},
	{OpJumpIfTrue, "JumpIfTrue", shapeA},
	{OpJumpUnless, "JumpUnless", fArith | fA},
	{OpJumpUnlessI, "JumpUnlessI", fArith | fImm | fA},
	{OpJumpIfFalseLtLocal, "JumpIfFalseLtLocal", shapeAB},
	{OpJumpIfFalseLeLocal, "JumpIfFalseLeLocal", shapeAB},
	{OpJumpIfFalseKeep, "JumpIfFalseKeep", shapeA},
	{OpJumpIfTrueKeep, "JumpIfTrueKeep", shapeA},
	{OpJumpIfNotNullishKeep, "JumpIfNotNullishKeep", shapeA},
	{OpJumpIfNotUndef, "JumpIfNotUndef", shapeA},
	{OpOptChain, "OptChain", shapeA},
	{OpOptCall, "OptCall", shapeA},
	// Exceptions
	{OpPushCatch, "PushCatch", shapeA},
	{OpPushFinally, "PushFinally", shapeA},
	{OpPopTry, "PopTry", shapeUnit},
	{OpThrow, "Throw", shapeUnit},
	{OpThrowConst, "ThrowConst", shapeA},
	{OpThrowRange, "ThrowRange", shapeA},
	{OpThrowReference, "ThrowReference", shapeA},
	{OpThrowSyntax, "ThrowSyntax", shapeA},
	{OpThrowType, "ThrowType", shapeA},
	{OpThrowUnsupported, "ThrowUnsupported", shapeA},
	// Properties, elements, objects, arrays, templates, regex
	{OpNewObject, "NewObject", shapeA},
	{OpNewArray, "NewArray", shapeA},
	{OpArrayPush, "ArrayPush", shapeUnit},
	{OpArraySpread, "ArraySpread", shapeUnit},
	{OpObjectSpread, "ObjectSpread", shapeUnit},
	{OpObjRest, "ObjRest", shapeA},
	{OpGetProp, "GetProp", fA | fICB},
	{OpGetPropLocal, "GetPropLocal", shapeAB},
	{OpGetPropW, "GetPropW", shapeA},
	{OpSetProp, "SetProp", fA | fICB},
	{OpDelProp, "DelProp", shapeA},
	{OpGetElem, "GetElem", shapeUnit},
	{OpSetElem, "SetElem", shapeUnit},
	{OpSetElemDrop, "SetElemDrop", shapeUnit},
	{OpDelElem, "DelElem", shapeUnit},
	{OpDefineField, "DefineField", shapeA},
	{OpDefineElem, "DefineElem", shapeUnit},
	{OpDefineAccessor, "DefineAccessor", fFlag | fA},
	{OpDefineAccessorElem, "DefineAccessorElem", fFlag},
	{OpDefineMethod, "DefineMethod", fTag | fA},
	{OpDefineClassField, "DefineClassField", fFlag | fA},
	{OpDestructProp, "DestructProp", shapeA},
	{OpDestructElem, "DestructElem", shapeUnit},
	{OpRequireCoercible, "RequireCoercible", shapeUnit},
	{OpCheckObject, "CheckObject", shapeUnit},
	{OpNameByKey, "NameByKey", fTag},
	{OpWriteKey, "WriteKey", shapeUnit},
	{OpConcat, "Concat", shapeA},
	{OpTemplate, "Template", shapeA},
	{OpRegExp, "RegExp", shapeUnit},
	// Functions, calls, closures, this, arguments, classes, super
	{OpClosure, "Closure", shapeA},
	{OpCall, "Call", shapeA},
	{OpCallSpread, "CallSpread", shapeUnit},
	{OpNew, "New", shapeA},
	{OpNewSpread, "NewSpread", shapeUnit},
	{OpGetMethod, "GetMethod", fA | fICB},
	{OpReturn, "Return", shapeUnit},
	{OpCtorReturn, "CtorReturn", fFlag},
	{OpThis, "This", shapeUnit},
	{OpCallee, "Callee", shapeUnit},
	{OpArguments, "Arguments", shapeUnit},
	{OpRest, "Rest", shapeA},
	{OpClass, "Class", fFlag},
	{OpHome, "Home", shapeUnit},
	{OpSetHome, "SetHome", shapeA},
	{OpSetFields, "SetFields", shapeUnit},
	{OpInitFields, "InitFields", shapeUnit},
	{OpInitStatic, "InitStatic", shapeUnit},
	{OpGetSuper, "GetSuper", fTag | fA},
	{OpPutSuper, "PutSuper", fTag | fA},
	{OpSuperCall, "SuperCall", shapeAB},
	{OpSuperBind, "SuperBind", shapeUnit},
	// Iterators, generators, async
	{OpForIn, "ForIn", shapeA},
	{OpGetIter, "GetIter", fTag | fA},
	{OpGetAsyncIter, "GetAsyncIter", fTag | fA},
	{OpIterNext, "IterNext", shapeAB},
	{OpIterStep, "IterStep", shapeA},
	{OpIterRest, "IterRest", shapeA},
	{OpIterClose, "IterClose", shapeA},
	{OpIterCloseQuiet, "IterCloseQuiet", shapeA},
	{OpGeneratorStart, "GeneratorStart", shapeUnit},
	{OpYield, "Yield", shapeA},
	{OpYieldDrop, "YieldDrop", shapeA},
	{OpYieldStar, "YieldStar", shapeA},
	{OpAwait, "Await", shapeUnit},
	{OpDelegateCall, "DelegateCall", fTag | shapeAB},
	{OpDelegateResult, "DelegateResult", fTag | fA},
	{OpAsyncClose, "AsyncClose", shapeAB},
}

// opWireTag maps each OpKind to its wire tag in opSpecs.
var opWireTag = buildOpWireTags()

// buildOpWireTags inverts opSpecs, panicking if any OpKind is missing or
// duplicated, since that is a programming error in this file.
func buildOpWireTags() [opKindCount]uint8 {
	// Check the table fits one-byte wire tags and map every kind to its tag.
	if len(opSpecs) > math.MaxUint8+1 {
		panic("bytecode: opcode table exceeds one-byte wire tags")
	}
	var tags [opKindCount]uint8
	var seen [opKindCount]bool
	for i, s := range opSpecs {
		if int(s.kind) >= opKindCount || seen[s.kind] {
			panic(fmt.Sprintf("bytecode: invalid or duplicate opcode table entry %s", s.name))
		}
		seen[s.kind] = true
		tags[s.kind] = uint8(i)
	}
	for k, ok := range seen {
		if !ok {
			panic(fmt.Sprintf("bytecode: OpKind %d missing from opcode table", k))
		}
	}
	return tags
}

// specOf returns the wire spec of kind.
func specOf(kind OpKind) (opSpec, uint8, bool) {
	if int(kind) >= opKindCount {
		return opSpec{}, 0, false
	}
	tag := opWireTag[kind]
	return opSpecs[tag], tag, true
}

// ---------- encoding ----------

// encoder appends little-endian and varint values to a growing buffer.
type encoder struct {
	out []byte
}

func (e *encoder) u8(v uint8) { e.out = append(e.out, v) }

func (e *encoder) boolean(v bool) {
	if v {
		e.u8(1)
	} else {
		e.u8(0)
	}
}

// varU32 writes v as an unsigned LEB128 varint.
func (e *encoder) varU32(v uint32) {
	if v < varintContinue {
		e.out = append(e.out, byte(v))
		return
	}
	e.out = binary.AppendUvarint(e.out, uint64(v))
}

// varI32 writes v zigzag-encoded so small magnitudes take one byte.
func (e *encoder) varI32(v int32) { e.varU32(uint32((v << 1) ^ (v >> 31))) }

func (e *encoder) f64(v float64) {
	e.out = binary.LittleEndian.AppendUint64(e.out, math.Float64bits(v))
}

// length writes a slice or string length, rejecting lengths beyond uint32.
func (e *encoder) length(n int) error {
	if uint64(n) > math.MaxUint32 {
		return fmt.Errorf("bytecode: serialized length %d exceeds uint32", n)
	}
	e.varU32(uint32(n))
	return nil
}

// str writes a length-prefixed UTF-8 string.
func (e *encoder) str(s string) error {
	if !utf8.ValidString(s) {
		return errors.New("bytecode: cannot encode invalid UTF-8 string")
	}
	if err := e.length(len(s)); err != nil {
		return err
	}
	e.out = append(e.out, s...)
	return nil
}

// EncodeModule serializes mod into the PSBC binary format.
func EncodeModule(mod *CompiledModule) ([]byte, error) {
	// Reject modules the format cannot encode and start the encoder.
	if mod == nil {
		return nil, errors.New("bytecode: cannot encode nil module")
	}
	if mod.Atoms == nil {
		return nil, errors.New("bytecode: cannot encode module without a string table")
	}
	e := &encoder{out: make([]byte, headerLen, initialEncodeSize+len(mod.Source.Name)+len(mod.Source.Code))}

	// Write the source, string table and program sections.
	if err := e.source(&mod.Source); err != nil {
		return nil, err
	}
	if err := e.strings(mod.Atoms); err != nil {
		return nil, err
	}
	if err := e.program(&mod.Program); err != nil {
		return nil, err
	}

	// Fill the header now that the payload is complete.
	payload := e.out[headerLen:]
	if uint64(len(payload)) > math.MaxUint32 {
		return nil, errors.New("bytecode: module payload exceeds uint32 bytes")
	}
	copy(e.out, moduleMagic[:])
	binary.LittleEndian.PutUint32(e.out[offVersion:], FormatVersion)
	binary.LittleEndian.PutUint64(e.out[offFingerprint:], formatFingerprint())
	binary.LittleEndian.PutUint32(e.out[offPayloadLen:], uint32(len(payload)))
	binary.LittleEndian.PutUint64(e.out[offChecksum:], payloadChecksum(payload))
	return e.out, nil
}

// source writes the module name, code, flags byte, and optional line offset.
func (e *encoder) source(src *ModuleSource) error {
	// Write the name and code, then the flags and the optional line offset.
	if err := e.str(src.Name); err != nil {
		return err
	}
	if err := e.str(src.Code); err != nil {
		return err
	}
	var flags uint8
	if src.TypeScript {
		flags |= srcFlagTypeScript
	}
	if src.LineOffset > 0 {
		flags |= srcFlagLineOffset
	}
	e.u8(flags)
	if src.LineOffset > 0 {
		e.varU32(src.LineOffset)
	}
	return nil
}

// strings writes the delta text blob, per-string lengths, and delta atom StrIDs.
func (e *encoder) strings(atoms *psstrings.ModuleStrings) error {
	// Write the delta text blob.
	text := atoms.DeltaText()
	if err := e.str(text); err != nil {
		return err
	}

	// Write the string end offsets as deltas, checking they are ordered and cover
	// the text.
	ends := atoms.DeltaEnds()
	if err := e.length(len(ends)); err != nil {
		return err
	}
	var prev uint32
	for _, end := range ends {
		if end < prev || int(end) > len(text) {
			return errors.New("bytecode: module string table offsets are not ascending")
		}
		e.varU32(end - prev)
		prev = end
	}
	if int(prev) != len(text) {
		return errors.New("bytecode: module string table offsets do not cover the text")
	}

	// Write the delta atom string IDs.
	ids := atoms.DeltaAtomStr()
	if err := e.length(len(ids)); err != nil {
		return err
	}
	for _, id := range ids {
		e.varU32(uint32(id))
	}
	return nil
}

// program writes the program tables and every function prototype.
func (e *encoder) program(p *Program) error {
	// Write whether the program names its constructors.
	e.boolean(p.NamesConstructor)

	// Constant pool literals.
	if err := e.length(len(p.Consts)); err != nil {
		return err
	}
	for i, v := range p.Consts {
		switch v.Kind {
		case value.KindUndef:
			e.u8(constUndef)
		case value.KindNull:
			e.u8(constNull)
		case value.KindBool:
			if v.Bool {
				e.u8(constTrue)
			} else {
				e.u8(constFalse)
			}
		case value.KindNum:
			e.u8(constNum)
			e.f64(v.Num)
		case value.KindStr:
			e.u8(constStr)
			e.varU32(v.Str)
		default:
			return fmt.Errorf("bytecode: const %d has non-literal kind %d", i, v.Kind)
		}
	}

	// BigInt literals bound to empty const slots.
	if err := e.length(len(p.BigInts)); err != nil {
		return err
	}
	for _, b := range p.BigInts {
		if err := e.bigInt(b); err != nil {
			return err
		}
	}

	// Global atoms.
	if err := e.length(len(p.Globals)); err != nil {
		return err
	}
	for _, g := range p.Globals {
		e.varU32(uint32(g))
	}

	// Tagged template sites.
	if err := e.length(len(p.Templates)); err != nil {
		return err
	}
	for i := range p.Templates {
		if err := e.template(&p.Templates[i]); err != nil {
			return err
		}
	}

	// Function prototypes.
	if err := e.length(len(p.Protos)); err != nil {
		return err
	}
	for i, proto := range p.Protos {
		if err := e.proto(proto); err != nil {
			return fmt.Errorf("bytecode: prototype %d: %w", i, err)
		}
	}
	return nil
}

// bigInt writes a const index, sign tag, and little-endian magnitude.
func (e *encoder) bigInt(b BigIntConst) error {
	// Reject constants with no value or too large, then write the index, sign and
	// magnitude.
	if b.Value == nil {
		return fmt.Errorf("bytecode: BigInt const %d has no value", b.Index)
	}
	if !bigIntFits(b.Value) {
		return fmt.Errorf("bytecode: BigInt const %d exceeds maximum size", b.Index)
	}
	e.varU32(b.Index)
	switch b.Value.Sign() {
	case 0:
		e.u8(bigZero)
		return nil
	case 1:
		e.u8(bigPositive)
	default:
		e.u8(bigNegative)
	}
	mag := b.Value.Bytes()
	if err := e.length(len(mag)); err != nil {
		return err
	}
	for i := len(mag) - 1; i >= 0; i-- {
		e.u8(mag[i])
	}
	return nil
}

// template writes cooked strings (absent for invalid escapes) and raw strings.
func (e *encoder) template(site *TemplateSite) error {
	// Write the cooked strings, absent for invalid escapes, then the raw strings.
	if err := e.length(len(site.Cooked)); err != nil {
		return err
	}
	for _, v := range site.Cooked {
		switch v.Kind {
		case value.KindUndef:
			e.u8(tagAbsent)
		case value.KindStr:
			e.u8(tagPresent)
			e.varU32(v.Str)
		default:
			return errors.New("bytecode: non-string template cooked value")
		}
	}
	if err := e.length(len(site.Raw)); err != nil {
		return err
	}
	for _, v := range site.Raw {
		if v.Kind != value.KindStr {
			return errors.New("bytecode: non-string template raw value")
		}
		e.varU32(v.Str)
	}
	return nil
}

// proto writes one function prototype's signature, flags, metadata, and code.
func (e *encoder) proto(p *FuncProto) error {
	// Reject a prototype without metadata or with a mismatched position table.
	if p == nil || p.Meta == nil {
		return errors.New("missing prototype or metadata")
	}
	meta := p.Meta
	if len(meta.Pos) != len(p.Code) {
		return fmt.Errorf("position table length %d does not match code length %d", len(meta.Pos), len(p.Code))
	}

	// Write the name, signature, flags and class.
	e.varU32(uint32(p.Name))
	e.varU32(p.NParams)
	e.varU32(p.Length)
	e.varU32(p.NLocals)
	e.u8(packProtoFlags(p))
	e.u8(p.Class)

	// Write the optional source text span.
	if meta.Text == nil {
		e.u8(tagAbsent)
	} else {
		e.u8(tagPresent)
		e.varU32(meta.Text.Start)
		e.varU32(meta.Text.End)
	}

	// Captures.
	if err := e.length(len(meta.Captures)); err != nil {
		return err
	}
	for _, c := range meta.Captures {
		switch c.Kind {
		case CaptureCell:
			e.u8(captureTagCell)
		case CaptureUpval:
			e.u8(captureTagUpval)
		default:
			return fmt.Errorf("unknown capture kind %d", c.Kind)
		}
		e.varU32(c.Slot)
	}

	// Code followed by delta-encoded source positions of the same length.
	if err := e.length(len(p.Code)); err != nil {
		return err
	}
	for pc, op := range p.Code {
		if err := e.op(op); err != nil {
			return fmt.Errorf("pc %d: %w", pc, err)
		}
	}
	var prevPos uint32
	for _, pos := range meta.Pos {
		e.varI32(int32(pos - prevPos))
		prevPos = pos
	}

	// Callee names and member access sites.
	if err := e.length(len(meta.Callees)); err != nil {
		return err
	}
	for _, c := range meta.Callees {
		e.varU32(c.PC)
		if err := e.str(c.Name); err != nil {
			return err
		}
	}
	if err := e.length(len(meta.Sites)); err != nil {
		return err
	}
	for _, s := range meta.Sites {
		e.varU32(s.PC)
		e.varU32(s.Object)
		e.varU32(s.Key)
	}
	return nil
}

// packProtoFlags packs the boolean prototype attributes into one byte.
func packProtoFlags(p *FuncProto) uint8 {
	var flags uint8
	for _, f := range [...]struct {
		set bool
		bit uint8
	}{
		{p.IsAsync, protoAsync}, {p.IsGenerator, protoGenerator}, {p.IsArrow, protoArrow},
		{p.IsProgram, protoProgram}, {p.IsModuleEntry, protoModuleEntry}, {p.Home, protoHome},
		{p.NeedsExtra, protoNeedsExtra}, {p.Implicit, protoImplicit},
	} {
		if f.set {
			flags |= f.bit
		}
	}
	return flags
}

// op writes an opcode wire tag followed by the operand fields of its shape.
func (e *encoder) op(op Op) error {
	// Look up the opcode wire tag.
	spec, tag, ok := specOf(op.Kind)
	if !ok {
		return fmt.Errorf("unknown opcode kind %d", op.Kind)
	}
	f := spec.fields

	// Reject operands the opcode shape does not encode and unknown Arith tags.
	if stray := (op.Tag != 0 && f&(fTag|fArith) == 0) ||
		(op.Flag && f&fFlag == 0) ||
		(op.Imm != 0 && f&fImm == 0) ||
		(op.A != 0 && f&fA == 0) ||
		(op.B != 0 && f&(fB|fICB) == 0) ||
		op.C != 0; stray {
		return fmt.Errorf("%s carries operands outside its encoded shape", spec.name)
	}
	if f&fArith != 0 && int(op.Tag) >= arithCount {
		return fmt.Errorf("%s has unknown Arith tag %d", spec.name, op.Tag)
	}

	// Write the wire tag and the operand fields the shape carries.
	e.u8(tag)
	if f&(fTag|fArith) != 0 {
		e.u8(op.Tag)
	}
	if f&fFlag != 0 {
		e.boolean(op.Flag)
	}
	if f&fImm != 0 {
		e.varI32(op.Imm)
	}
	if f&fA != 0 {
		e.varU32(op.A)
	}
	if f&fB != 0 {
		e.varU32(op.B)
	}
	return nil
}

// bigIntFits reports whether n lies in [-2^MaxBigIntBits, 2^MaxBigIntBits).
func bigIntFits(n *big.Int) bool {
	bits := n.BitLen()
	if bits <= MaxBigIntBits {
		return true
	}
	// Only -2^MaxBigIntBits itself needs one more magnitude bit.
	return n.Sign() < 0 && bits == MaxBigIntBits+1 && n.TrailingZeroBits() == MaxBigIntBits
}

// ---------- decoding ----------

// reader is a bounds-checked cursor over module bytes.
type reader struct {
	data []byte
	pos  int
}

func (r *reader) remaining() int { return len(r.data) - r.pos }

func (r *reader) u8() (uint8, *DecodeError) {
	if r.pos >= len(r.data) {
		return 0, errEOF()
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

func (r *reader) boolean() (bool, *DecodeError) {
	b, err := r.u8()
	if err != nil {
		return false, err
	}
	switch b {
	case 0:
		return false, nil
	case 1:
		return true, nil
	}
	return false, invalidf("invalid boolean byte %d.", b)
}

func (r *reader) take(n int) ([]byte, *DecodeError) {
	if n < 0 || n > r.remaining() {
		return nil, errEOF()
	}
	out := r.data[r.pos : r.pos+n]
	r.pos += n
	return out, nil
}

func (r *reader) f64() (float64, *DecodeError) {
	b, err := r.take(8)
	if err != nil {
		return 0, err
	}
	return math.Float64frombits(binary.LittleEndian.Uint64(b)), nil
}

// Varint layout: 7 payload bits per byte, high bit set on continuation bytes.
const (
	varintPayloadBits       = 7
	varintPayloadMask       = 0x7f
	varintContinue          = 0x80
	varintMaxBytes          = 5
	varintLastShift         = varintPayloadBits * (varintMaxBytes - 1)
	varintLastMax     uint8 = 0x0f // only 4 bits remain for the fifth byte of a uint32
)

// varU32 reads an unsigned LEB128 varint, rejecting overflow and truncation.
func (r *reader) varU32() (uint32, *DecodeError) {
	if r.pos < len(r.data) {
		if b := r.data[r.pos]; b < varintContinue {
			r.pos++
			return uint32(b), nil
		}
	}
	var out uint32
	for shift := 0; shift <= varintLastShift; shift += varintPayloadBits {
		b, err := r.u8()
		if err != nil {
			return 0, err
		}
		if shift == varintLastShift && b > varintLastMax {
			return 0, errVarintOverflow
		}
		out |= uint32(b&varintPayloadMask) << shift
		if b < varintContinue {
			return out, nil
		}
	}
	return 0, errVarintUnterminated
}

// varI32 reads a zigzag-encoded signed varint.
func (r *reader) varI32() (int32, *DecodeError) {
	zz, err := r.varU32()
	if err != nil {
		return 0, err
	}
	return int32(zz>>1) ^ -int32(zz&1), nil
}

// count reads an item count, rejecting counts that could not fit in the
// remaining input when every item needs at least minBytes bytes.
func (r *reader) count(minBytes int) (int, *DecodeError) {
	n, err := r.varU32()
	if err != nil {
		return 0, err
	}
	if uint64(n) > uint64(r.remaining()/max(minBytes, 1)) {
		return 0, errCountExceeds
	}
	return int(n), nil
}

// str reads a length-prefixed UTF-8 string.
func (r *reader) str() (string, *DecodeError) {
	// Read the length, check it fits the input and decode the UTF-8 text.
	n, err := r.varU32()
	if err != nil {
		return "", err
	}
	if uint64(n) > uint64(r.remaining()) {
		return "", errEOF()
	}
	b, _ := r.take(int(n))
	if !utf8.Valid(b) {
		return "", errInvalidUTF8
	}
	return string(b), nil
}

// isCharBoundary reports whether i is a UTF-8 boundary within valid string s.
func isCharBoundary(s string, i int) bool {
	return i == 0 || i == len(s) || (i > 0 && i < len(s) && utf8.RuneStart(s[i]))
}

// moduleDecoder holds the reader plus tables needed to validate references.
type moduleDecoder struct {
	r          reader
	source     ModuleSource
	atoms      *psstrings.ModuleStrings
	totalBufs  int
	totalAtoms int
}

// DecodeModule decodes and fully validates a PSBC blob produced by EncodeModule
// in the same build.
func DecodeModule(data []byte) (*CompiledModule, *DecodeError) {
	// Check the header and read the source and string table sections.
	if err := checkHeader(data); err != nil {
		return nil, err
	}
	d := &moduleDecoder{r: reader{data: data, pos: headerLen}}
	if err := d.decodeSource(); err != nil {
		return nil, err
	}
	if err := d.decodeStrings(); err != nil {
		return nil, err
	}

	// Read the program and reject trailing bytes.
	prog, err := d.decodeProgram()
	if err != nil {
		return nil, err
	}
	if n := d.r.remaining(); n != 0 {
		return nil, invalidf("%d trailing byte(s).", n)
	}

	// Validate the decoded program and build the module.
	if err := validateProgram(prog, d.atoms, len(d.source.Code)); err != nil {
		return nil, err
	}
	return &CompiledModule{Program: *prog, Atoms: d.atoms, Source: d.source}, nil
}

// checkHeader verifies magic, version, build fingerprint, payload length, and checksum.
func checkHeader(data []byte) *DecodeError {
	// Check the magic and the header length.
	if len(data) < magicLen || [magicLen]byte(data[:magicLen]) != moduleMagic {
		if len(data) < magicLen {
			return errEOF()
		}
		return invalidf("bad magic header (expected PSBC).")
	}
	if len(data) < headerLen {
		return errEOF()
	}

	// Check the format version and the build fingerprint.
	if v := binary.LittleEndian.Uint32(data[offVersion:]); v != FormatVersion {
		return &DecodeError{message: fmt.Sprintf(
			"Unsupported module bytecode format version %d (expected %d).", v, FormatVersion)}
	}
	if binary.LittleEndian.Uint64(data[offFingerprint:]) != formatFingerprint() {
		return &DecodeError{message: "Incompatible module bytes: produced by a different build of isojs."}
	}

	// Check the payload length and checksum.
	payload := data[headerLen:]
	want := binary.LittleEndian.Uint32(data[offPayloadLen:])
	switch {
	case uint64(len(payload)) < uint64(want):
		return errEOF()
	case uint64(len(payload)) > uint64(want):
		return invalidf("%d trailing byte(s).", uint64(len(payload))-uint64(want))
	}
	if payloadChecksum(payload) != binary.LittleEndian.Uint64(data[offChecksum:]) {
		return invalidf("payload checksum mismatch.")
	}
	return nil
}

// decodeSource reads the ModuleSource section.
func (d *moduleDecoder) decodeSource() *DecodeError {
	// Read the name and code.
	r := &d.r
	name, err := r.str()
	if err != nil {
		return err
	}
	code, err := r.str()
	if err != nil {
		return err
	}

	// Read the flags and reject unknown ones.
	flags, err := r.u8()
	if err != nil {
		return err
	}
	if flags&^srcFlagsKnown != 0 {
		return invalidf("unknown module source flags.")
	}

	// Read the optional line offset and build the source.
	var lineOffset uint32
	if flags&srcFlagLineOffset != 0 {
		if lineOffset, err = r.varU32(); err != nil {
			return err
		}
	}
	d.source = ModuleSource{
		Name:       name,
		Code:       code,
		TypeScript: flags&srcFlagTypeScript != 0,
		LineOffset: lineOffset,
	}
	return nil
}

// decodeStrings reads the delta string table relative to the base image.
func (d *moduleDecoder) decodeStrings() *DecodeError {
	// Read the text blob and the base image sizes.
	r := &d.r
	text, err := r.str()
	if err != nil {
		return err
	}
	baseBufs, baseAtoms := psstrings.BaseImage().Counts()

	// Per-string lengths become cumulative end offsets on UTF-8 boundaries.
	nbufs, err := r.count(1)
	if err != nil {
		return err
	}
	d.totalBufs = baseBufs + nbufs
	if d.totalBufs > maxStrings {
		return invalidf("string table exceeds capacity.")
	}
	ends := make([]uint32, 0, min(nbufs, maxPrealloc))
	var end uint64
	for range nbufs {
		n, err := r.varU32()
		if err != nil {
			return err
		}
		end += uint64(n)
		if end > uint64(len(text)) || !isCharBoundary(text, int(end)) {
			return invalidf("string slice offset out of bounds.")
		}
		ends = append(ends, uint32(end))
	}
	if end != uint64(len(text)) {
		return invalidf("trailing bytes in string text blob.")
	}

	// Delta atoms map to StrIDs in the combined table.
	natoms, err := r.count(1)
	if err != nil {
		return err
	}
	d.totalAtoms = baseAtoms + natoms
	if d.totalAtoms > maxStrings {
		return invalidf("atom table exceeds capacity.")
	}
	atomStr := make([]psstrings.StrID, 0, min(natoms, maxPrealloc))
	for range natoms {
		id, err := r.varU32()
		if err != nil {
			return err
		}
		if uint64(id) >= uint64(d.totalBufs) {
			return invalidf("atom string %d out of bounds.", id)
		}
		atomStr = append(atomStr, psstrings.StrID(id))
	}
	d.atoms = psstrings.ModuleStringsFromDelta(text, ends, atomStr)
	return nil
}

// strID reads a string reference and checks it against the string table.
func (d *moduleDecoder) strID() (psstrings.StrID, *DecodeError) {
	id, err := d.r.varU32()
	if err != nil {
		return 0, err
	}
	if uint64(id) >= uint64(d.totalBufs) {
		return 0, invalidf("string index %d out of bounds.", id)
	}
	return psstrings.StrID(id), nil
}

// atom reads an atom reference and checks it against the atom table.
func (d *moduleDecoder) atom() (psstrings.Atom, *DecodeError) {
	a, err := d.r.varU32()
	if err != nil {
		return 0, err
	}
	if !atomValid(d.atoms, d.totalAtoms, psstrings.Atom(a)) {
		return 0, invalidf("atom index %d out of bounds.", a)
	}
	return psstrings.Atom(a), nil
}

// atomValid reports whether a names a live atom in atoms.
func atomValid(atoms *psstrings.ModuleStrings, total int, a psstrings.Atom) bool {
	return uint64(a) < uint64(total) && atoms.AtomStr(a) != psstrings.NoAtom
}

// decodeProgram reads the Program tables and prototypes.
func (d *moduleDecoder) decodeProgram() (*Program, *DecodeError) {
	// Read the names constructors flag, the constants and the BigInts.
	r := &d.r
	prog := &Program{}
	var err *DecodeError
	if prog.NamesConstructor, err = r.boolean(); err != nil {
		return nil, err
	}
	if prog.Consts, err = d.decodeConsts(); err != nil {
		return nil, err
	}
	if prog.BigInts, err = d.decodeBigInts(prog.Consts); err != nil {
		return nil, err
	}

	// Globals.
	n, err := r.count(1)
	if err != nil {
		return nil, err
	}
	prog.Globals = make([]psstrings.Atom, 0, min(n, maxPrealloc))
	for range n {
		g, err := d.atom()
		if err != nil {
			return nil, err
		}
		prog.Globals = append(prog.Globals, g)
	}

	// Read the tagged template sites.
	if prog.Templates, err = d.decodeTemplates(); err != nil {
		return nil, err
	}

	// Prototypes; the first is the module entry.
	n, err = r.count(minProtoBytes)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, invalidf("module contains no function prototypes.")
	}
	prog.Protos = make([]*FuncProto, 0, min(n, maxPrealloc))
	for i := range n {
		p, err := d.decodeProto(i == 0)
		if err != nil {
			return nil, err
		}
		prog.Protos = append(prog.Protos, p)
	}
	return prog, nil
}

// decodeConsts reads the constant pool literals.
func (d *moduleDecoder) decodeConsts() ([]value.Value, *DecodeError) {
	// Read the pool size and decode each literal by its tag.
	r := &d.r
	n, err := r.count(1)
	if err != nil {
		return nil, err
	}
	consts := make([]value.Value, 0, min(n, maxPrealloc))
	for range n {
		tag, err := r.u8()
		if err != nil {
			return nil, err
		}
		var v value.Value
		switch tag {
		case constUndef:
			v = value.Undef()
		case constNull:
			v = value.Null()
		case constFalse:
			v = value.BoolVal(false)
		case constTrue:
			v = value.BoolVal(true)
		case constNum:
			f, err := r.f64()
			if err != nil {
				return nil, err
			}
			v = value.NumVal(f)
		case constStr:
			id, err := d.strID()
			if err != nil {
				return nil, err
			}
			v = value.StrVal(uint32(id))
		default:
			return nil, invalidf("unknown const tag %d.", tag)
		}
		consts = append(consts, v)
	}
	return consts, nil
}

// decodeBigInts reads BigInt literals bound to strictly ascending, empty const slots.
func (d *moduleDecoder) decodeBigInts(consts []value.Value) ([]BigIntConst, *DecodeError) {
	// Read the BigInt count and each literal bound to its const slot.
	r := &d.r
	n, err := r.count(minBigIntBytes)
	if err != nil {
		return nil, err
	}
	out := make([]BigIntConst, 0, min(n, maxPrealloc))
	for i := range n {
		idx, err := r.varU32()
		if err != nil {
			return nil, err
		}
		if i > 0 && idx <= out[i-1].Index {
			return nil, invalidf("duplicate or out-of-order BigInt const index %d.", idx)
		}
		if uint64(idx) >= uint64(len(consts)) {
			return nil, invalidf("BigInt const index %d out of bounds.", idx)
		}
		if consts[idx].Kind != value.KindUndef {
			return nil, invalidf("BigInt const slot %d is not empty.", idx)
		}
		sign, err := r.u8()
		if err != nil {
			return nil, err
		}
		v := new(big.Int)
		switch sign {
		case bigZero:
		case bigPositive, bigNegative:
			size, err := r.varU32()
			if err != nil {
				return nil, err
			}
			if size > maxBigIntBytes {
				return nil, invalidf("BigInt constant exceeds maximum size.")
			}
			le, err := r.take(int(size))
			if err != nil {
				return nil, err
			}
			be := make([]byte, len(le))
			for j, b := range le {
				be[len(le)-1-j] = b
			}
			v.SetBytes(be)
			if sign == bigNegative {
				v.Neg(v)
			}
		default:
			return nil, invalidf("unknown BigInt sign tag %d.", sign)
		}
		if !bigIntFits(v) {
			return nil, invalidf("BigInt constant exceeds maximum size.")
		}
		out = append(out, BigIntConst{Index: idx, Value: v})
	}
	return out, nil
}

// decodeTemplates reads tagged template sites with matching cooked/raw lengths.
func (d *moduleDecoder) decodeTemplates() ([]TemplateSite, *DecodeError) {
	// Read the template site count and each site's cooked and raw values.
	r := &d.r
	n, err := r.count(minTemplateBytes)
	if err != nil {
		return nil, err
	}
	sites := make([]TemplateSite, 0, min(n, maxPrealloc))
	for range n {
		ncooked, err := r.count(1)
		if err != nil {
			return nil, err
		}
		cooked := make([]value.Value, 0, min(ncooked, maxPrealloc))
		for range ncooked {
			tag, err := r.u8()
			if err != nil {
				return nil, err
			}
			switch tag {
			case tagAbsent:
				cooked = append(cooked, value.Undef())
			case tagPresent:
				id, err := d.strID()
				if err != nil {
					return nil, err
				}
				cooked = append(cooked, value.StrVal(uint32(id)))
			default:
				return nil, invalidf("unknown template cooked tag %d.", tag)
			}
		}
		nraw, err := r.count(1)
		if err != nil {
			return nil, err
		}
		raw := make([]value.Value, 0, min(nraw, maxPrealloc))
		for range nraw {
			id, err := d.strID()
			if err != nil {
				return nil, err
			}
			raw = append(raw, value.StrVal(uint32(id)))
		}
		if len(cooked) != len(raw) {
			return nil, invalidf("template cooked/raw length mismatch.")
		}
		sites = append(sites, TemplateSite{Cooked: cooked, Raw: raw})
	}
	return sites, nil
}

// decodeProto reads one function prototype and assigns its inline cache slots.
func (d *moduleDecoder) decodeProto(entry bool) (*FuncProto, *DecodeError) {
	// Read the name and signature.
	r := &d.r
	name, err := d.atom()
	if err != nil {
		return nil, err
	}
	var sig [3]uint32 // nparams, length, nlocals
	for i := range sig {
		if sig[i], err = r.varU32(); err != nil {
			return nil, err
		}
	}
	nparams, length, nlocals := sig[0], sig[1], sig[2]
	if nlocals > MaxLocals || nparams > nlocals {
		return nil, invalidf("invalid function local/param counts.")
	}

	// Read the flags and class.
	flags, err := r.u8()
	if err != nil {
		return nil, err
	}
	class, err := r.u8()
	if err != nil {
		return nil, err
	}

	// Build the prototype from the decoded fields.
	p := &FuncProto{
		Name:          name,
		NParams:       nparams,
		Length:        length,
		NLocals:       nlocals,
		SourceTag:     ProgramSourceTag,
		IsAsync:       flags&protoAsync != 0,
		IsGenerator:   flags&protoGenerator != 0,
		IsArrow:       flags&protoArrow != 0,
		IsProgram:     flags&protoProgram != 0,
		IsModuleEntry: flags&protoModuleEntry != 0,
		Home:          flags&protoHome != 0,
		NeedsExtra:    flags&protoNeedsExtra != 0,
		Implicit:      flags&protoImplicit != 0,
		Class:         class,
	}
	if err := checkProtoFlags(p, entry); err != nil {
		return nil, err
	}

	// Read the source text span.
	meta := &ProtoMeta{}
	if meta.Text, err = d.decodeTextSpan(); err != nil {
		return nil, err
	}

	// Captures; the module entry has no enclosing scope to capture from.
	ncap, err := r.count(minCaptureBytes)
	if err != nil {
		return nil, err
	}
	if entry && ncap != 0 {
		return nil, invalidf("module entry prototype cannot have captures.")
	}
	meta.Captures = make([]Capture, 0, min(ncap, maxPrealloc))
	for range ncap {
		tag, err := r.u8()
		if err != nil {
			return nil, err
		}
		var kind CaptureKind
		switch tag {
		case captureTagCell:
			kind = CaptureCell
		case captureTagUpval:
			kind = CaptureUpval
		default:
			return nil, invalidf("unknown capture tag %d.", tag)
		}
		slot, err := r.varU32()
		if err != nil {
			return nil, err
		}
		meta.Captures = append(meta.Captures, Capture{Kind: kind, Slot: slot})
	}

	// Code followed by delta-encoded source positions.
	ncode, err := r.count(minOpBytes)
	if err != nil {
		return nil, err
	}
	if ncode == 0 {
		return nil, invalidf("function prototype has empty bytecode.")
	}
	code := make([]Op, 0, min(ncode, maxPrealloc))
	for range ncode {
		op, err := r.op()
		if err != nil {
			return nil, err
		}
		code = append(code, op)
	}
	meta.Pos = make([]uint32, 0, min(ncode, maxPrealloc))
	var pos uint32
	for range ncode {
		delta, err := r.varI32()
		if err != nil {
			return nil, err
		}
		pos += uint32(delta)
		meta.Pos = append(meta.Pos, pos)
	}

	// Callee names and member sites, each in strictly ascending pc order.
	ncallee, err := r.count(minCalleeBytes)
	if err != nil {
		return nil, err
	}
	meta.Callees = make([]CalleeInfo, 0, min(ncallee, maxPrealloc))
	for i := range ncallee {
		pc, err := r.varU32()
		if err != nil {
			return nil, err
		}
		if uint64(pc) >= uint64(ncode) || (i > 0 && pc <= meta.Callees[i-1].PC) {
			return nil, invalidf("callee entry pc out of order or bounds.")
		}
		calleeName, err := r.str()
		if err != nil {
			return nil, err
		}
		meta.Callees = append(meta.Callees, CalleeInfo{PC: pc, Name: calleeName})
	}
	nsite, err := r.count(minSiteBytes)
	if err != nil {
		return nil, err
	}
	meta.Sites = make([]MemberSite, 0, min(nsite, maxPrealloc))
	for i := range nsite {
		var s [3]uint32 // pc, object offset, key offset
		for j := range s {
			if s[j], err = r.varU32(); err != nil {
				return nil, err
			}
		}
		if uint64(s[0]) >= uint64(ncode) || (i > 0 && s[0] <= meta.Sites[i-1].PC) {
			return nil, invalidf("member site pc out of order or bounds.")
		}
		meta.Sites = append(meta.Sites, MemberSite{PC: s[0], Object: s[1], Key: s[2]})
	}

	// Assign inline cache slots and attach the code and metadata.
	meta.ICLen = AssignICSlots(code)
	p.Code = code
	p.Meta = meta
	p.IC = NewIC(int(meta.ICLen))
	return p, nil
}

// checkProtoFlags enforces the flag invariants of entry and nested prototypes.
func checkProtoFlags(p *FuncProto, entry bool) *DecodeError {
	// Reject unknown class kinds, program prototypes and entry flags on nested
	// prototypes.
	if p.Class != ClassNone && p.Class != ClassBase && p.Class != ClassDerived {
		return invalidf("unknown class kind %d.", p.Class)
	}
	if p.IsProgram {
		return invalidf("module prototype cannot set is_program.")
	}
	if !entry {
		if p.IsModuleEntry {
			return invalidf("non-entry prototype cannot set is_module_entry.")
		}
		return nil
	}
	if packProtoFlags(p) != protoModuleEntry || p.Class != ClassNone || p.NParams != 0 || p.Length != 0 {
		return invalidf("invalid module entry prototype flags or signature.")
	}
	return nil
}

// decodeTextSpan reads an optional function source span within the module code.
func (d *moduleDecoder) decodeTextSpan() (*SourceRange, *DecodeError) {
	// Read the presence tag.
	r := &d.r
	tag, err := r.u8()
	if err != nil {
		return nil, err
	}
	switch tag {
	case tagAbsent:
		return nil, nil
	case tagPresent:
	default:
		return nil, invalidf("unknown text span tag %d.", tag)
	}

	// Read the start and end offsets.
	start, err := r.varU32()
	if err != nil {
		return nil, err
	}
	end, err := r.varU32()
	if err != nil {
		return nil, err
	}

	// Check the span lies on character boundaries within the code.
	code := d.source.Code
	if start > end || uint64(end) > uint64(len(code)) ||
		!isCharBoundary(code, int(start)) || !isCharBoundary(code, int(end)) {
		return nil, invalidf("function source span out of bounds.")
	}
	return &SourceRange{Start: start, End: end}, nil
}

// op reads one opcode and the operand fields of its shape.
func (r *reader) op() (Op, *DecodeError) {
	// Read the wire tag and look up its shape.
	tag, err := r.u8()
	if err != nil {
		return Op{}, err
	}
	if int(tag) >= len(opSpecs) {
		return Op{}, invalidf("unknown Op tag %d.", tag)
	}
	spec := opSpecs[tag]
	f := spec.fields
	op := Op{Kind: spec.kind}

	// Read the tag operand and check an Arith tag.
	if f&(fTag|fArith) != 0 {
		if op.Tag, err = r.u8(); err != nil {
			return Op{}, err
		}
		if f&fArith != 0 && int(op.Tag) >= arithCount {
			return Op{}, invalidf("unknown Arith tag %d.", op.Tag)
		}
	}

	// Read the flag, immediate and A and B operands.
	if f&fFlag != 0 {
		if op.Flag, err = r.boolean(); err != nil {
			return Op{}, err
		}
	}
	if f&fImm != 0 {
		if op.Imm, err = r.varI32(); err != nil {
			return Op{}, err
		}
	}
	if f&fA != 0 {
		if op.A, err = r.varU32(); err != nil {
			return Op{}, err
		}
	}
	if f&fB != 0 {
		if op.B, err = r.varU32(); err != nil {
			return Op{}, err
		}
	}
	return op, nil
}

// ---------- structural validation ----------

// protoValidator checks one prototype's operands against program and frame bounds.
type protoValidator struct {
	prog       *Program
	atoms      *psstrings.ModuleStrings
	totalAtoms int
	maxObjProp uint32
	proto      *FuncProto
	slotFlags  []uint8
}

func (v *protoValidator) atom(a uint32) *DecodeError {
	if !atomValid(v.atoms, v.totalAtoms, psstrings.Atom(a)) {
		return invalidf("opcode atom %d out of bounds.", a)
	}
	return nil
}

func (v *protoValidator) constant(i uint32) *DecodeError {
	if uint64(i) >= uint64(len(v.prog.Consts)) {
		return invalidf("opcode const %d out of bounds.", i)
	}
	return nil
}

func (v *protoValidator) global(i uint32) *DecodeError {
	if uint64(i) >= uint64(len(v.prog.Globals)) {
		return invalidf("opcode global %d out of bounds.", i)
	}
	return nil
}

func (v *protoValidator) template(i uint32) *DecodeError {
	if uint64(i) >= uint64(len(v.prog.Templates)) {
		return invalidf("opcode template %d out of bounds.", i)
	}
	return nil
}

func (v *protoValidator) local(l uint32) *DecodeError {
	if l >= v.proto.NLocals {
		return invalidf("local slot %d out of bounds (%d).", l, v.proto.NLocals)
	}
	return nil
}

// locals checks several local slots at once.
func (v *protoValidator) locals(ls ...uint32) *DecodeError {
	for _, l := range ls {
		if err := v.local(l); err != nil {
			return err
		}
	}
	return nil
}

// markLocal checks l and records how it is used.
func (v *protoValidator) markLocal(l uint32, use uint8) *DecodeError {
	if err := v.local(l); err != nil {
		return err
	}
	v.slotFlags[l] |= use
	return nil
}

// iterSlot checks that an iterator's two consecutive locals exist.
func (v *protoValidator) iterSlot(slot uint32) *DecodeError {
	if uint64(slot)+1 >= uint64(v.proto.NLocals) {
		return invalidf("iterator slot %d out of bounds (%d).", slot, v.proto.NLocals)
	}
	return nil
}

func (v *protoValidator) upval(u uint32) *DecodeError {
	if n := len(v.proto.Meta.Captures); uint64(u) >= uint64(n) {
		return invalidf("upvalue slot %d out of bounds (%d).", u, n)
	}
	return nil
}

func (v *protoValidator) jump(t uint32) *DecodeError {
	if n := len(v.proto.Code); uint64(t) >= uint64(n) {
		return invalidf("jump target %d out of bounds (%d).", t, n)
	}
	return nil
}

// packedLocals checks both 16-bit halves of a packed local pair.
func (v *protoValidator) packedLocals(packed uint32) *DecodeError {
	return v.locals(packed&lowHalfMask, packed>>halfShift)
}

// following requires at least n instructions after pc.
func (v *protoValidator) following(pc, n int, what string) *DecodeError {
	if pc+n >= len(v.proto.Code) {
		return invalidf("%s.", what)
	}
	return nil
}

// validateProgram checks every instruction operand across all prototypes so
// malformed bytecode cannot index out of bounds or reserve excessive memory.
func validateProgram(prog *Program, atoms *psstrings.ModuleStrings, sourceLen int) *DecodeError {
	_, totalAtoms := atoms.Counts()
	v := &protoValidator{
		prog:       prog,
		atoms:      atoms,
		totalAtoms: totalAtoms,
		maxObjProp: uint32(min(max(sourceLen, minNewObjectProps), maxNewObjectProps)),
	}
	for _, p := range prog.Protos {
		if err := v.validateProto(p); err != nil {
			return err
		}
	}
	return nil
}

// validateProto checks one prototype, including exclusive NewCell initialization
// of every closure cell slot.
func (v *protoValidator) validateProto(p *FuncProto) *DecodeError {
	// Require a terminating Return or Throw and visit every instruction with fresh
	// slot flags.
	v.proto = p
	if last := p.Code[len(p.Code)-1].Kind; last != OpReturn && last != OpThrow {
		return invalidf("function bytecode does not terminate with Return/Throw.")
	}
	v.slotFlags = append(v.slotFlags[:0], make([]uint8, p.NLocals)...)
	for pc, op := range p.Code {
		if err := v.validateOp(pc, op); err != nil {
			return err
		}
	}

	// Cells read, written, or captured must be created by NewCell in this frame
	// and never overwritten by a plain local write.
	for slot, f := range v.slotFlags {
		if f&slotCellUse != 0 &&
			(uint32(slot) < p.NParams || f&slotNewCell == 0 || f&slotNonCellWrite != 0) {
			return invalidf("closure cell slot is not initialized exclusively by NewCell.")
		}
	}
	return nil
}

// validateOp checks the operands of the instruction at pc.
func (v *protoValidator) validateOp(pc int, op Op) *DecodeError {
	switch op.Kind {
	// Closures mark captured cells in the enclosing frame.
	case OpClosure:
		if uint64(op.A) >= uint64(len(v.prog.Protos)) {
			return invalidf("closure proto %d out of bounds.", op.A)
		}
		for _, c := range v.prog.Protos[op.A].Meta.Captures {
			var err *DecodeError
			if c.Kind == CaptureCell {
				err = v.markLocal(c.Slot, slotCellUse)
			} else {
				err = v.upval(c.Slot)
			}
			if err != nil {
				return err
			}
		}

	// Program tables.
	case OpConst, OpThrowType, OpThrowUnsupported, OpThrowSyntax, OpThrowRange, OpThrowReference:
		return v.constant(op.A)
	case OpGetGlobal, OpTypeofGlobal:
		return v.global(op.A)
	case OpTemplate:
		return v.template(op.A)
	case OpNewObject:
		if op.A > v.maxObjProp {
			return invalidf("NewObject property reservation %d exceeds cap (%d).", op.A, v.maxObjProp)
		}

	// Cells.
	case OpNewCell:
		return v.markLocal(op.A, slotNewCell)
	case OpGetCell, OpSetCell:
		return v.markLocal(op.A, slotCellUse)
	case OpGetCellChk:
		if err := v.atom(op.B); err != nil {
			return err
		}
		return v.markLocal(op.A, slotCellUse)

	// Plain locals.
	case OpSetLocal, OpAddLocal, OpAddLocalI, OpSubLocalI, OpIncLocal, OpDecLocal:
		return v.markLocal(op.A, slotNonCellWrite)
	case OpGetLocal, OpArithLocalL, OpArithLocalR:
		return v.local(op.A)
	case OpGetLocal2, OpArithLocals, OpGetElemLocalOff, OpPrepElemLocalOff, OpSetElemLocalOff:
		return v.locals(op.A, op.B)
	case OpGetLocalChk, OpGetPropLocal:
		if err := v.local(op.A); err != nil {
			return err
		}
		return v.atom(op.B)
	case OpMulAddLocals, OpMulSubLocals, OpAddMulLocals, OpSubMulLocals:
		return v.locals(uint32(op.Tag), op.A, op.B)
	case OpDot2Locals:
		if err := v.packedLocals(op.A); err != nil {
			return err
		}
		return v.packedLocals(op.B)
	case OpForLoopLt, OpForLoopLe:
		if op.A&forLoopUnusedBits != 0 {
			return invalidf("non-zero unused bits in ForLoop operands.")
		}
		idx, lim := op.A&byteMask, (op.A>>halfShift)&byteMask
		if err := v.local(lim); err != nil {
			return err
		}
		if err := v.markLocal(idx, slotNonCellWrite); err != nil {
			return err
		}
		return v.jump(op.B)
	case OpLocalStore:
		return v.validateLocalStore(op)
	case OpSuperCall:
		return v.local(op.B)

	// Upvalues.
	case OpGetUpval, OpSetUpval:
		return v.upval(op.A)
	case OpGetUpvalChk:
		if err := v.upval(op.A); err != nil {
			return err
		}
		return v.atom(op.B)

	// Atom-keyed property and class operations.
	case OpThrowConst, OpGetProp, OpSetProp, OpDestructProp, OpGetPropW, OpGetMethod,
		OpDelProp, OpDefineField, OpDefineAccessor, OpDefineClassField:
		return v.atom(op.A)
	case OpNameByKey:
		if op.Tag > maxNameByKeyMode {
			return invalidf("invalid NameByKey mode %d.", op.Tag)
		}
	case OpDefineMethod:
		return v.atomWithFlags(op, defineMethodFlags, "DefineMethod")
	case OpGetSuper:
		return v.atomWithFlags(op, getSuperFlags, "GetSuper")
	case OpPutSuper:
		return v.atomWithFlags(op, putSuperFlags, "PutSuper")

	// Jumps.
	case OpJump, OpJumpIfFalse, OpJumpIfTrue, OpJumpUnless, OpJumpUnlessI, OpJumpIfFalseKeep,
		OpJumpIfTrueKeep, OpJumpIfNotNullishKeep, OpJumpIfNotUndef, OpOptChain, OpOptCall,
		OpPushCatch, OpPushFinally:
		return v.jump(op.A)
	case OpJumpIfFalseLtLocal, OpJumpIfFalseLeLocal:
		if err := v.packedLocals(op.B); err != nil {
			return err
		}
		return v.jump(op.A)

	// Generators resume at the following instruction(s).
	case OpYield, OpYieldDrop:
		if err := v.jump(op.A); err != nil {
			return err
		}
		return v.following(pc, 1, "Yield at end of bytecode")
	case OpYieldStar:
		if err := v.jump(op.A); err != nil {
			return err
		}
		return v.following(pc, 2, "YieldStar without resume target")

	// Iterators.
	case OpGetIter, OpGetAsyncIter:
		if err := v.iterSlot(op.A); err != nil {
			return err
		}
		if op.Tag > maxIterKind {
			return invalidf("invalid iterator context %d.", op.Tag)
		}
		v.slotFlags[op.A] |= slotNonCellWrite
		v.slotFlags[op.A+1] |= slotNonCellWrite
	case OpIterNext, OpAsyncClose:
		if err := v.iterSlot(op.A); err != nil {
			return err
		}
		return v.jump(op.B)
	case OpDelegateCall:
		if err := v.iterSlot(op.A); err != nil {
			return err
		}
		if op.Tag&^delegateFlagsKnown != 0 || op.Tag&delegateReqMask > ReqThrow {
			return invalidf("invalid DelegateCall flags %d.", op.Tag)
		}
		if err := v.jump(op.B); err != nil {
			return err
		}
		return v.following(pc, 2, "DelegateCall without continuation instruction")
	case OpDelegateResult:
		if err := v.jump(op.A); err != nil {
			return err
		}
		if op.Tag > ReqThrow {
			return invalidf("invalid DelegateResult kind %d.", op.Tag)
		}
	case OpIterStep, OpIterRest, OpIterClose, OpIterCloseQuiet:
		return v.iterSlot(op.A)
	case OpForIn:
		if err := v.iterSlot(op.A); err != nil {
			return err
		}
		v.slotFlags[op.A] |= slotNonCellWrite
		v.slotFlags[op.A+1] |= slotNonCellWrite

	// Operand-free or unchecked-immediate instructions.
	case OpNop, OpUndef, OpNull, OpTrue, OpFalse, OpUninit, OpInt, OpPop, OpDup, OpDup2,
		OpSwap, OpRot3, OpRot3Back, OpAdd, OpSub, OpMul, OpDiv, OpMod, OpPow, OpBitAnd,
		OpBitOr, OpBitXor, OpShl, OpShr, OpUShr, OpEq, OpNe, OpStrictEq, OpStrictNe, OpLt,
		OpLe, OpGt, OpGe, OpIn, OpInstanceOf, OpNeg, OpNot, OpBitNot, OpTypeof, OpToNumber,
		OpToNumeric, OpToStr, OpToKey, OpInc, OpDec, OpAddI, OpSubI, OpMulI, OpDivI, OpArithI,
		OpPopTry, OpThrow, OpNewArray, OpArrayPush, OpArraySpread, OpObjectSpread, OpObjRest,
		OpGetElem, OpSetElem, OpSetElemDrop, OpDelElem, OpDefineElem, OpDefineAccessorElem,
		OpDestructElem, OpRequireCoercible, OpCheckObject, OpWriteKey, OpConcat, OpRegExp,
		OpCall, OpCallSpread, OpNew, OpNewSpread, OpReturn, OpCtorReturn, OpThis, OpCallee,
		OpArguments, OpRest, OpClass, OpHome, OpSetHome, OpSetFields, OpInitFields,
		OpInitStatic, OpSuperBind, OpGeneratorStart, OpAwait:

	default:
		return invalidf("opcode %d has no validation rule.", op.Kind)
	}
	return nil
}

// atomWithFlags checks an atom operand in A and a flags byte in Tag limited to mask.
func (v *protoValidator) atomWithFlags(op Op, mask uint8, name string) *DecodeError {
	if err := v.atom(op.A); err != nil {
		return err
	}
	if op.Tag&^mask != 0 {
		return invalidf("invalid %s flags %d.", name, op.Tag)
	}
	return nil
}

// validateLocalStore checks a fused LocalStore: A packs the destination local in
// its low byte and the source local in its high half; B is a local, a packed
// element offset, or an immediate depending on Tag.
func (v *protoValidator) validateLocalStore(op Op) *DecodeError {
	// Check the kind, the destination encoding and the destination and source
	// locals.
	if op.Tag > maxLocalOp {
		return invalidf("invalid LocalStore kind %d.", op.Tag)
	}
	if op.A&localStoreUnused != 0 {
		return invalidf("non-zero unused bits in LocalStore destination.")
	}
	if err := v.local(op.A >> halfShift); err != nil {
		return err
	}
	if err := v.markLocal(op.A&byteMask, slotNonCellWrite); err != nil {
		return err
	}
	switch {
	case op.Tag <= LocalOpDiv:
		return v.local(op.B)
	case op.Tag == LocalOpGetElem:
		if op.B>>elemOffsetShift != 0 {
			return invalidf("non-zero unused bits in LocalStore element offset.")
		}
		return v.local(op.B & lowHalfMask)
	}

	// Immediate kinds carry an arbitrary value.
	return nil
}
