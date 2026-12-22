package ir

// Op is an instruction opcode.
//
// The VM is a value-stack machine (AGENTS.md §6): expressions evaluate on an
// operand stack and local variables live in a slot array indexed by A. An
// instruction has only two operands, so anything of variable length is encoded
// as "the count goes in B, the values are already on the stack".
type Op uint16

const (
	OpNop Op = iota

	// --- 定数と変数 ---

	// OpLoadConst pushes Consts[A].
	OpLoadConst
	// OpLoadLocal pushes local cell A.
	OpLoadLocal
	// OpStoreLocal pops a value into local cell A. It fails on a constant.
	OpStoreLocal
	// OpInitLocal pops a value into local cell A once. Only a constant cell
	// is initialized this way, and only the first time.
	OpInitLocal
	// OpLoadCapture pushes captured cell A, which the enclosing frame shares.
	OpLoadCapture
	// OpStoreCapture pops a value into captured cell A.
	OpStoreCapture
	// OpLoadGlobal pushes global cell A.
	OpLoadGlobal
	// OpStoreGlobal pops a value into global cell A.
	OpStoreGlobal
	// OpInitGlobal pops a value into global cell A once.
	OpInitGlobal
	// OpLoadSpecial pushes the system value A (『それ』『対象』など).
	OpLoadSpecial
	// OpStoreSpecial pops a value into the system value A.
	OpStoreSpecial

	// --- スタック操作 ---

	// OpPop discards the top of the stack.
	OpPop
	// OpDup duplicates the top of the stack.
	OpDup

	// --- 演算子 ---

	// OpBinary applies binary operator A to the two values on the stack.
	OpBinary
	// OpUnary applies unary operator A to the value on the stack.
	OpUnary
	// OpBinaryAt applies a binary operator to two operands read straight from
	// where they live, and pushes the result. It is what the peephole pass
	// makes of 『Load;Load;Binary』: three dispatches and four stack
	// operations become one dispatch and one push.
	//
	// A packs the operator and the two operand kinds (→ EncodeBinaryAt),
	// B is the index of the left operand and C of the right.
	OpBinaryAt
	// OpBinaryAtStoreLocal applies a binary operator to two operands read
	// straight from where they live, and stores the result directly into
	// local cell dst without touching the operand stack. It fuses
	// 『Load;Load;Binary;StoreLocal』 into a single instruction.
	//
	// A packs the operator, two operand kinds, and dst local slot
	// (→ EncodeBinaryAtStoreLocal), B is left index, C is right index.
	OpBinaryAtStoreLocal
	// OpBinaryStoreLocal pops two operands, applies operator A, and stores
	// the result directly into local slot B without pushing it to stack.
	// It fuses 『Binary; StoreLocal』.
	OpBinaryStoreLocal
	// OpBinaryStoreGlobal pops two operands, applies operator A, and stores
	// the result directly into global slot B without pushing it to stack.
	// It fuses 『Binary; StoreGlobal』.
	OpBinaryStoreGlobal
	// OpStoreSoreAndLocal reads value from local slot A, and stores it into both
	// 『それ』 (SpecialSore) and local slot B, without using the operand stack.
	// It fuses 『LoadLocal; Dup; StoreSpecial; StoreLocal』.
	OpStoreSoreAndLocal
	// OpStoreSoreAndGlobal reads value from local slot A, and stores it into both
	// 『それ』 (SpecialSore) and global slot B, without using the operand stack.
	// It fuses 『LoadLocal; Dup; StoreSpecial; StoreGlobal』.
	OpStoreSoreAndGlobal

	// --- 集合 ---

	// OpMakeArray pops B values and pushes an array of them.
	OpMakeArray
	// OpMakeDict pops B key/value pairs and pushes a dictionary.
	OpMakeDict
	// OpIndexGet pops B indexes and a container, and pushes the element.
	OpIndexGet
	// OpIndexGetAt reads container and 1-D index straight from where they live,
	// and pushes the element onto the operand stack. It fuses 『Load;Load;IndexGet 1』.
	//
	// A packs container and index source kinds (→ EncodeIndexGetAt),
	// B is container slot, C is index slot/const.
	OpIndexGetAt
	// OpIndexSet pops a value, B indexes and a container, and stores.
	OpIndexSet
	// OpIterKeys pops a container and pushes the array of keys to iterate:
	// the indexes of an array, or the keys of a dictionary in insertion order.
	OpIterKeys
	// OpLen pops an array and pushes its length.
	OpLen

	// --- 呼び出し ---

	// OpCallStd calls stdlib function A with B arguments from the stack.
	OpCallStd
	// OpCallUser calls Funcs[A] with B arguments from the stack.
	OpCallUser
	// OpCallValue calls the function value under B arguments on the stack.
	OpCallValue
	// OpMakeFunc pushes a function value referring to Funcs[A].
	OpMakeFunc
	// OpReturn returns the top of the stack from the current function.
	OpReturn

	// --- 制御 ---

	// OpJump continues at Code[A].
	OpJump
	// OpJumpIfFalse pops a value and continues at Code[A] when it is falsy.
	OpJumpIfFalse
	// OpJumpIfTrue pops a value and continues at Code[A] when it is truthy.
	OpJumpIfTrue
	// OpJumpIfBinaryAt evaluates a binary condition on two operands and jumps to
	// Code[A] if the result is truthy, without touching the operand stack.
	// It fuses 『BinaryAt; JumpIfTrue』 into one instruction.
	//
	// A is target PC, B is left index, C packs op, left/right Src, and right index
	// (→ EncodeJumpBinaryAt).
	OpJumpIfBinaryAt
	// OpJumpIfNotBinaryAt evaluates a binary condition on two operands and jumps to
	// Code[A] if the result is falsy, without touching the operand stack.
	// It fuses 『BinaryAt; JumpIfFalse』 into one instruction.
	//
	// A is target PC, B is left index, C packs op, left/right Src, and right index
	// (→ EncodeJumpBinaryAt).
	OpJumpIfNotBinaryAt

	// --- 例外 ---

	// OpTry starts an error-monitored region whose handler is at Code[A].
	OpTry
	// OpEndTry ends the innermost error-monitored region.
	OpEndTry
	// OpThrow raises the value on the stack as a runtime error.
	OpThrow

	// OpEnsureArray は配列をそのまま残し、それ以外の値を一要素配列に包む。
	// 新しい命令は既存IRの番号を保つため末尾へ追加する。
	OpEnsureArray

	// OpBinaryWith は左辺をスタックから取り、右辺を取得元から直に読んで
	// 二項演算し、結果を積む。『Load;Binary』をまとめたもの
	// (式の途中の結果に変数や定数を足す『(式) + X』の形)。
	//
	// A は演算子と右辺の取得元 (→ EncodeBinaryWith)、B は右辺の添字。
	OpBinaryWith
	// OpBinaryWithStoreLocal は OpBinaryWith の結果を積まずにローカル C へ
	// 代入する。『Load;Binary;StoreLocal』をまとめたもの。
	OpBinaryWithStoreLocal
	// OpCopyToLocal は取得元 A の B 番目を、スタックを経ずにローカル C へ
	// 代入する。『Load;StoreLocal』をまとめたもの (変数の写しや定数の代入)。
	OpCopyToLocal
	// OpIndexSetAt は container・添字・値を取得元から直に読んで1次元の添字代入を
	// 行い、書き戻すべき container を積む。『Load;Load;Load;IndexSet 1』をまとめたもの。
	//
	// A は3つの取得元 (→ EncodeIndexSetAt)、B は container の添字、
	// C は添字の添字と値の添字 (→ EncodeIndexSetAtOperands)。
	OpIndexSetAt
	// OpReturnAt は取得元 A の B 番目を、スタックを経ずにそのまま戻り値にする。
	// 『Load;Return 1』をまとめたもの。
	OpReturnAt
	// OpBinaryReturn はスタックの2値に二項演算 A を適用し、結果をそのまま
	// 戻り値にする。『Binary;Return 1』をまとめたもの。
	OpBinaryReturn
	// OpBinaryAtReturn は両辺を取得元から直に読んで二項演算し、結果をそのまま
	// 戻り値にする。『Load;Load;Binary;Return 1』をまとめたもの。
	//
	// A は演算子と両辺の取得元 (→ EncodeBinaryAt)、B は左辺の添字、C は右辺の添字。
	OpBinaryAtReturn
)

// BinaryOp identifies the operator an OpBinary instruction applies. The names
// match the parser's operator names so the compiler can map them directly.
type BinaryOp uint16

const (
	BinAdd         BinaryOp = iota // +  … 両辺を parseFloat してから足す
	BinSub                         // -
	BinMul                         // *
	BinDiv                         // ÷ /
	BinIntDiv                      // ÷÷
	BinMod                         // %
	BinPow                         // ^ **
	BinConcat                      // &  … 文字列連結
	BinEq                          // eq
	BinNotEq                       // noteq
	BinStrictEq                    // ===
	BinStrictNotEq                 // !==
	BinLt                          // lt
	BinLtEq                        // lteq
	BinGt                          // gt
	BinGtEq                        // gteq
	BinShiftL                      // shift_l
	BinShiftR                      // shift_r
	BinShiftR0                     // shift_r0
)

// Src says where a fused instruction reads an operand from. It covers the
// places a value can be fetched without touching the operand stack, which is
// the whole point of fusing: 『それ』 などのシステム値は入れていない (フレーム
// ごとの読み分けが要り、素直な添字にならないため)。
type Src uint8

const (
	SrcConst   Src = iota // Consts[i]
	SrcLocal              // ローカルセル i
	SrcCapture            // 捕捉セル i
	SrcGlobal             // グローバルセル i
	// SrcSpecial はシステム値 i (『回数』『それ』など)。読み出しは
	// OpLoadSpecial と同じく、フレーム系はフレームから、それ以外はVMから読む。
	SrcSpecial
	// srcCount is how many operand sources there are, for range checks.
	srcCount
)

// Valid reports whether the id names an operand source.
func (s Src) Valid() bool { return s < srcCount }

func (s Src) String() string {
	switch s {
	case SrcConst:
		return "Const"
	case SrcLocal:
		return "Local"
	case SrcCapture:
		return "Capture"
	case SrcGlobal:
		return "Global"
	case SrcSpecial:
		return "Special"
	}
	return "Src?"
}

// The A operand of OpBinaryAt holds three small numbers side by side. Keeping
// the layout in these two functions means nothing else has to know it.
const (
	binaryAtOpBits           = 8
	binaryAtKindBits         = 4
	binaryAtOpMask    int32  = 1<<binaryAtOpBits - 1
	binaryAtKindMask  int32  = 1<<binaryAtKindBits - 1
	binaryAtDstShift         = binaryAtOpBits + binaryAtKindBits*2 // 16
	binaryAtIndexMask uint32 = 1<<16 - 1
)

// EncodeBinaryAt packs an operator and its two operand kinds into the A
// operand of an OpBinaryAt instruction.
func EncodeBinaryAt(op BinaryOp, left, right Src) int32 {
	return int32(op)&binaryAtOpMask |
		int32(left)&binaryAtKindMask<<binaryAtOpBits |
		int32(right)&binaryAtKindMask<<(binaryAtOpBits+binaryAtKindBits)
}

// DecodeBinaryAt unpacks what EncodeBinaryAt made.
func DecodeBinaryAt(a int32) (op BinaryOp, left, right Src) {
	return BinaryOp(a & binaryAtOpMask),
		Src(a >> binaryAtOpBits & binaryAtKindMask),
		Src(a >> (binaryAtOpBits + binaryAtKindBits) & binaryAtKindMask)
}

// EncodeBinaryAtStoreLocal packs an operator, two operand kinds, and dst local slot.
func EncodeBinaryAtStoreLocal(op BinaryOp, left, right Src, dstLocal int32) int32 {
	return int32(uint32(EncodeBinaryAt(op, left, right)) |
		(uint32(dstLocal)&binaryAtIndexMask)<<binaryAtDstShift)
}

// DecodeBinaryAtStoreLocal unpacks what EncodeBinaryAtStoreLocal made.
func DecodeBinaryAtStoreLocal(a int32) (op BinaryOp, left, right Src, dstLocal int32) {
	op, left, right = DecodeBinaryAt(a)
	dstLocal = int32(uint32(a) >> binaryAtDstShift & binaryAtIndexMask)
	return op, left, right, dstLocal
}

// EncodeJumpBinaryAt packs operator, operand sources, and right index into C.
func EncodeJumpBinaryAt(op BinaryOp, left, right Src, rightIndex int32) int32 {
	return int32(uint32(EncodeBinaryAt(op, left, right)) |
		(uint32(rightIndex)&binaryAtIndexMask)<<binaryAtDstShift)
}

// DecodeJumpBinaryAt unpacks what EncodeJumpBinaryAt made.
func DecodeJumpBinaryAt(c int32) (op BinaryOp, left, right Src, rightIndex int32) {
	op, left, right = DecodeBinaryAt(c)
	rightIndex = int32(uint32(c) >> binaryAtDstShift & binaryAtIndexMask)
	return op, left, right, rightIndex
}

// EncodeBinaryWith packs an operator and the right operand's source into the A
// operand of OpBinaryWith / OpBinaryWithStoreLocal. The layout is OpBinaryAt's
// with the left source left as zero, so one decoder serves both.
func EncodeBinaryWith(op BinaryOp, right Src) int32 {
	return EncodeBinaryAt(op, 0, right)
}

// DecodeBinaryWith unpacks what EncodeBinaryWith made.
func DecodeBinaryWith(a int32) (op BinaryOp, right Src) {
	op, _, right = DecodeBinaryAt(a)
	return op, right
}

// ReadsSpecial reports whether inst reads system value id, either as a plain
// OpLoadSpecial or as an operand a fused instruction reads in place
// (SrcSpecial). Anything that scans code for who reads a system value — the
// VM deciding which functions need 『引数』 built — must go through this, or it
// misses the reads the peephole pass folded away.
func ReadsSpecial(inst Inst, id Special) bool {
	is := func(src Src, index int32) bool { return src == SrcSpecial && index == int32(id) }
	switch inst.Op {
	case OpLoadSpecial:
		return inst.A == int32(id)
	case OpBinaryAt:
		_, left, right := DecodeBinaryAt(inst.A)
		return is(left, inst.B) || is(right, inst.C)
	case OpBinaryAtStoreLocal:
		_, left, right, _ := DecodeBinaryAtStoreLocal(inst.A)
		return is(left, inst.B) || is(right, inst.C)
	case OpJumpIfBinaryAt, OpJumpIfNotBinaryAt:
		_, left, right, rightIdx := DecodeJumpBinaryAt(inst.C)
		return is(left, inst.B) || is(right, rightIdx)
	case OpIndexGetAt:
		arrSrc, idxSrc := DecodeIndexGetAt(inst.A)
		return is(arrSrc, inst.B) || is(idxSrc, inst.C)
	case OpBinaryWith, OpBinaryWithStoreLocal:
		_, right := DecodeBinaryWith(inst.A)
		return is(right, inst.B)
	case OpCopyToLocal, OpReturnAt:
		return is(Src(inst.A), inst.B)
	case OpIndexSetAt:
		arrSrc, idxSrc, valSrc := DecodeIndexSetAt(inst.A)
		idx, val := DecodeIndexSetAtOperands(inst.C)
		return is(arrSrc, inst.B) || is(idxSrc, idx) || is(valSrc, val)
	case OpBinaryAtReturn:
		_, left, right := DecodeBinaryAt(inst.A)
		return is(left, inst.B) || is(right, inst.C)
	}
	return false
}

// EncodeIndexGetAt packs container and index sources into A.
func EncodeIndexGetAt(arrSrc, idxSrc Src) int32 {
	return int32(arrSrc) | (int32(idxSrc) << 4)
}

// DecodeIndexGetAt unpacks container and index sources from A.
func DecodeIndexGetAt(a int32) (arrSrc, idxSrc Src) {
	return Src(a & 0xF), Src((a >> 4) & 0xF)
}

// EncodeIndexSetAt は container・添字・値の取得元を OpIndexSetAt の A へ詰める。
func EncodeIndexSetAt(arrSrc, idxSrc, valSrc Src) int32 {
	return int32(arrSrc) | int32(idxSrc)<<4 | int32(valSrc)<<8
}

// DecodeIndexSetAt は EncodeIndexSetAt が詰めた取得元を取り出す。
func DecodeIndexSetAt(a int32) (arrSrc, idxSrc, valSrc Src) {
	return Src(a & 0xF), Src((a >> 4) & 0xF), Src((a >> 8) & 0xF)
}

// EncodeIndexSetAtOperands は添字の添字と値の添字 (どちらも16ビット) を
// OpIndexSetAt の C へ詰める。値の添字が32768以上なら C は負になる。
func EncodeIndexSetAtOperands(idx, val int32) int32 {
	return int32(uint32(idx)&0xFFFF) | int32(uint32(val)&0xFFFF)<<16
}

// DecodeIndexSetAtOperands は EncodeIndexSetAtOperands が詰めた添字を取り出す。
func DecodeIndexSetAtOperands(c int32) (idx, val int32) {
	return int32(uint32(c) & 0xFFFF), int32(uint32(c) >> 16 & 0xFFFF)
}

// Special identifies one of the values the language keeps outside the ordinary
// variable scopes.
//
// 『それ』 and 『引数』 belong to the running function, the way a local does. The others are
// shared by the whole program, because that is where the TypeScript version
// keeps them (its system variable table).
type Special uint16

const (
	SpecialSore         Special = iota // それ
	SpecialTarget                      // 対象
	SpecialTargetKey                   // 対象キー
	SpecialKaisu                       // 回数
	SpecialErrorMessage                // エラーメッセージ
	SpecialMatched                     // 抽出文字列
	SpecialArgs                        // 引数
	// SpecialCount is how many system values there are, for range checks.
	SpecialCount
)

// SpecialNames gives each system value its nadesiko name.
var SpecialNames = [SpecialCount]string{
	SpecialSore: "それ", SpecialTarget: "対象", SpecialTargetKey: "対象キー",
	SpecialKaisu: "回数", SpecialErrorMessage: "エラーメッセージ", SpecialMatched: "抽出文字列",
	SpecialArgs: "引数",
}

// SpecialByName finds a system value by name.
func SpecialByName(name string) (Special, bool) {
	for i, n := range SpecialNames {
		if n == name {
			return Special(i), true
		}
	}
	return 0, false
}

// IsFrameSpecial reports whether the value belongs to the running function
// rather than to the program as a whole.
func (s Special) IsFrameSpecial() bool {
	switch s {
	case SpecialSore, SpecialTarget, SpecialTargetKey, SpecialKaisu, SpecialErrorMessage, SpecialArgs:
		return true
	default:
		return false
	}
}

// Valid reports whether the id names a system value.
func (s Special) Valid() bool { return s < SpecialCount }

func (s Special) String() string {
	if s.Valid() {
		return SpecialNames[s]
	}
	return "Special?"
}

// UnaryOp identifies the operator an OpUnary instruction applies.
type UnaryOp uint16

const (
	UnaryNot UnaryOp = iota // not
	UnaryNeg                // 単項マイナス
)

// opNames gives each opcode a readable name for disassembly and errors.
var opNames = map[Op]string{
	OpNop: "Nop", OpLoadConst: "LoadConst",
	OpLoadLocal: "LoadLocal", OpStoreLocal: "StoreLocal", OpInitLocal: "InitLocal",
	OpLoadCapture: "LoadCapture", OpStoreCapture: "StoreCapture",
	OpLoadGlobal: "LoadGlobal", OpStoreGlobal: "StoreGlobal", OpInitGlobal: "InitGlobal",
	OpLoadSpecial: "LoadSpecial", OpStoreSpecial: "StoreSpecial",
	OpPop: "Pop", OpDup: "Dup",
	OpBinary: "Binary", OpUnary: "Unary", OpBinaryAt: "BinaryAt",
	OpBinaryAtStoreLocal: "BinaryAtStoreLocal",
	OpBinaryStoreLocal:   "BinaryStoreLocal",
	OpBinaryStoreGlobal:  "BinaryStoreGlobal",
	OpStoreSoreAndLocal:  "StoreSoreAndLocal",
	OpStoreSoreAndGlobal: "StoreSoreAndGlobal",
	OpMakeArray:          "MakeArray", OpMakeDict: "MakeDict",
	OpIndexGet: "IndexGet", OpIndexGetAt: "IndexGetAt", OpIndexSet: "IndexSet",
	OpIterKeys: "IterKeys", OpLen: "Len",
	OpCallStd: "CallStd", OpCallUser: "CallUser", OpCallValue: "CallValue",
	OpMakeFunc: "MakeFunc",
	OpReturn:   "Return",
	OpJump:     "Jump", OpJumpIfFalse: "JumpIfFalse", OpJumpIfTrue: "JumpIfTrue",
	OpJumpIfBinaryAt: "JumpIfBinaryAt", OpJumpIfNotBinaryAt: "JumpIfNotBinaryAt",
	OpTry: "Try", OpEndTry: "EndTry", OpThrow: "Throw",
	OpEnsureArray: "EnsureArray",
	OpBinaryWith:  "BinaryWith", OpBinaryWithStoreLocal: "BinaryWithStoreLocal",
	OpCopyToLocal: "CopyToLocal",
	OpIndexSetAt:  "IndexSetAt",
	OpReturnAt:    "ReturnAt", OpBinaryReturn: "BinaryReturn", OpBinaryAtReturn: "BinaryAtReturn",
}

func (o Op) String() string {
	if name, ok := opNames[o]; ok {
		return name
	}
	return "Op?"
}
