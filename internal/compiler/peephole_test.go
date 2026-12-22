package compiler_test

// 覗き穴最適化のテスト。「命令が減ったこと」と「意味が変わらないこと」を
// 別々に見る。減ったかどうかだけを見ていると、消してはいけないものを消した
// ときに気づけない。

import (
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/ir"
	"github.com/kujirahand/nadesiko3go/internal/vm"
)

func TestFuseBinary(t *testing.T) {
	// 変数どうし・変数と定数・グローバルと、取得元の組み合わせを変える
	tests := []struct{ code, want string }{
		{"A=3\nB=4\n(A+B)を表示", "7"},
		{"A=3\n(A*2)を表示", "6"},
		{"A=「あ」\n(A&A)を表示", "ああ"},
		{"●(Aの)倍とは\n(A*2)で戻る\nここまで\n(5の倍)を表示", "10"},
		// 捕捉した変数も取得元になる
		{"A=1\nF=関数(B)\n\t(A+B)で戻る\nここまで\nF(2)を表示", "3"},
	}
	for _, tt := range tests {
		if got := run(t, tt.code); got != tt.want {
			t.Errorf("%q = %q, want %q", tt.code, got, tt.want)
		}
	}

	ops := mainOps(t, "A=3\nB=4\n(A+B)を表示")
	if ops[ir.OpBinaryAt] != 1 {
		t.Errorf("BinaryAt にまとまっていない: %v", ops)
	}
	if ops[ir.OpBinary] != 0 {
		t.Errorf("Binary が残っている: %v", ops)
	}
}

func TestFuseBinaryAtStoreLocal(t *testing.T) {
	tests := []struct{ code, want string }{
		{"●テストとは\n\tA=1\n\tA=A+2\n\tAで戻る\nここまで\nテストを表示", "3"},
		{"●(Nの)ステップとは\n\tN=N*2\n\tNで戻る\nここまで\n(5のステップ)を表示", "10"},
		{"S=0\nIを1から5まで繰り返す\n\tS=S+I\nここまで\nSを表示", "15"},
	}
	for _, tt := range tests {
		if got := run(t, tt.code); got != tt.want {
			t.Errorf("%q = %q, want %q", tt.code, got, tt.want)
		}
	}

	prog, err := vm.CompileProgram("●テストとは\n\tA=1\n\tA=A+2\n\tAで戻る\nここまで", "main.nako3")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, fn := range prog.Funcs {
		for _, inst := range fn.Code {
			if inst.Op == ir.OpBinaryAtStoreLocal {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("BinaryAtStoreLocal にまとまっていない")
	}
}

func TestFuseJumpBinaryAt(t *testing.T) {
	prog, err := vm.CompileProgram("A=1\nもしA=1ならば\n\t「はい」を表示\n違えば\n\t「いいえ」を表示\nここまで", "main.nako3")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, inst := range prog.Funcs[prog.Main].Code {
		if inst.Op == ir.OpJumpIfNotBinaryAt || inst.Op == ir.OpJumpIfBinaryAt {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("JumpIf(Not)BinaryAt にまとまっていない: %v", prog.Funcs[prog.Main].Code)
	}
}

func TestFuseBinaryStore(t *testing.T) {
	prog, err := vm.CompileProgram("●(Aで)テストとは\n  B=0\n  B=B+(A*2)\n  Bで戻る\nここまで\nS=0\nI=1\nS=S+(I*2)\nSを表示", "main.nako3")
	if err != nil {
		t.Fatal(err)
	}
	var foundLocal, foundGlobal bool
	for _, fn := range prog.Funcs {
		for _, inst := range fn.Code {
			if inst.Op == ir.OpBinaryStoreLocal {
				foundLocal = true
			}
			if inst.Op == ir.OpBinaryStoreGlobal {
				foundGlobal = true
			}
		}
	}
	if !foundLocal {
		t.Errorf("BinaryStoreLocal にまとまっていない")
	}
	if !foundGlobal {
		t.Errorf("BinaryStoreGlobal にまとまっていない")
	}
}

func TestFuseStoreSoreAndVar(t *testing.T) {
	prog, err := vm.CompileProgram("●テストとは\n  Iを1から5まで繰り返す\n    Iを表示\n  ここまで\nここまで\nIを1から5まで繰り返す\n  Iを表示\nここまで", "main.nako3")
	if err != nil {
		t.Fatal(err)
	}
	var foundLocal, foundGlobal bool
	for _, fn := range prog.Funcs {
		for _, inst := range fn.Code {
			if inst.Op == ir.OpStoreSoreAndLocal {
				foundLocal = true
			}
			if inst.Op == ir.OpStoreSoreAndGlobal {
				foundGlobal = true
			}
		}
	}
	if !foundLocal {
		t.Errorf("StoreSoreAndLocal にまとまっていない")
	}
	if !foundGlobal {
		t.Errorf("StoreSoreAndGlobal にまとまっていない")
	}
}

func TestFuseIndexGetAt(t *testing.T) {
	prog, err := vm.CompileProgram("A=[10, 20, 30]\nI=1\nA[I]を表示", "main.nako3")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, inst := range prog.Funcs[prog.Main].Code {
		if inst.Op == ir.OpIndexGetAt {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("IndexGetAt にまとまっていない: %v", prog.Funcs[prog.Main].Code)
	}
}

// TestFuseKeepsJumpTargets checks the rewrite around code something jumps to.
// 命令を消すと番号がずれるので、飛び先のつけ替えを間違えると、条件分岐が
// 別の場所へ飛ぶ。値が合っていれば、飛び先も合っている。
func TestFuseKeepsJumpTargets(t *testing.T) {
	tests := []struct{ code, want string }{
		{"S=0\nIを1から5まで繰り返す\n\tS=S+I\nここまで\nSを表示", "15"},
		{"A=1\nもしA=1ならば\n\t「はい」を表示\n違えば\n\t「いいえ」を表示\nここまで", "はい"},
		{"A=2\nもしA=1ならば\n\t「はい」を表示\n違えば\n\t「いいえ」を表示\nここまで", "いいえ"},
		{"I=0\nIが3未満の間繰り返す\n\tI=I+1\nここまで\nIを表示", "3"},
		{"エラー監視\n\t1のエラー発生\nエラーならば\n\t「捕まえた」を表示\nここまで", "捕まえた"},
		{"S=0\n10回\n\tもし回数=5ならば\n\t\t抜ける\n\tここまで\n\tS=S+1\nここまで\nSを表示", "4"},
		{"S=0\n10回\n\tもし回数=5ならば\n\t\t続ける\n\tここまで\n\tS=S+1\nここまで\nSを表示", "9"},
	}
	for _, tt := range tests {
		if got := run(t, tt.code); got != tt.want {
			t.Errorf("%q = %q, want %q", tt.code, got, tt.want)
		}
	}
}

// TestDropLoadPop checks that a value fetched and thrown away costs nothing.
// 戻り値のない命令は『LoadConst 未定義; Pop』で終わるので、文の数だけ効く。
func TestDropLoadPop(t *testing.T) {
	if got, want := run(t, "1を表示\n2を表示"), "1\n2"; got != want {
		t.Errorf("= %q, want %q", got, want)
	}
	ops := mainOps(t, "1を表示\n2を表示")
	// 残ってよい LoadConst は『それ』の初期化1つと、表示の引数2つ
	if n := ops[ir.OpLoadConst]; n != 3 {
		t.Errorf("捨てられる LoadConst が残っている: %d (want 3)", n)
	}
}

// TestPeepholeKeepsSore pins the value 『それ』 ends up with. 『Dup;
// StoreSpecial; Pop』 をまとめる規則は、捨てるのは結果だけで『それ』への
// 代入は残す、という約束の上に立っている。
func TestPeepholeKeepsSore(t *testing.T) {
	tests := []struct{ code, want string }{
		{"「あいう」の文字数\nそれを表示", "3"},
		{"1に2を足す\nそれを表示", "3"},
		// 戻り値のない命令は『それ』を変えない
		{"1に2を足す\n「x」を表示\nそれを表示", "x\n3"},
	}
	for _, tt := range tests {
		if got := run(t, tt.code); got != tt.want {
			t.Errorf("%q = %q, want %q", tt.code, got, tt.want)
		}
	}
}

// allOps counts how many times each opcode appears in every function.
func allOps(t *testing.T, code string) map[ir.Op]int {
	t.Helper()
	prog, err := vm.CompileProgram(code, "main.nako3")
	if err != nil {
		t.Fatalf("%q: %v", code, err)
	}
	got := map[ir.Op]int{}
	for _, fn := range prog.Funcs {
		for _, inst := range fn.Code {
			got[inst.Op]++
		}
	}
	return got
}

func TestFuseBinaryWith(t *testing.T) {
	tests := []struct {
		code, want string
		op         ir.Op
	}{
		// 『(式) + X』を戻す → BinaryWith
		{"●(AとBの)計算とは\n\t((A*2)+B)で戻る\nここまで\n(3と4の計算)を表示", "10", ir.OpBinaryWith},
		// 『C = (式) + X』 → BinaryWithStoreLocal
		{"●(AとBの)計算とは\n\tC=(A*2)+B\n\tCで戻る\nここまで\n(3と4の計算)を表示", "10", ir.OpBinaryWithStoreLocal},
		// 左辺が文字列でも演算子の意味は変わらない
		{"●(AとBの)連結とは\n\tC=(A&「-」)&B\n\tCで戻る\nここまで\n(「あ」と「い」の連結)を表示", "あ-い", ir.OpBinaryWithStoreLocal},
		// 右辺が定数
		{"●(Aの)計算とは\n\tC=(A*A)-1\n\tCで戻る\nここまで\n(5の計算)を表示", "24", ir.OpBinaryWithStoreLocal},
	}
	for _, tt := range tests {
		if got := run(t, tt.code); got != tt.want {
			t.Errorf("%q = %q, want %q", tt.code, got, tt.want)
		}
		if ops := allOps(t, tt.code); ops[tt.op] == 0 {
			t.Errorf("%q: %s にまとまっていない: %v", tt.code, tt.op, ops)
		}
	}
}

func TestFuseCopyToLocal(t *testing.T) {
	tests := []struct{ code, want string }{
		{"●テストとは\n\tA=5\n\tB=A\n\tBで戻る\nここまで\nテストを表示", "5"},
		{"●テストとは\n\tA=「文字」\n\tAで戻る\nここまで\nテストを表示", "文字"},
		// 写したあとに元を変えても、写した先は変わらない
		{"●テストとは\n\tA=1\n\tB=A\n\tA=2\n\t(A&B)で戻る\nここまで\nテストを表示", "21"},
	}
	for _, tt := range tests {
		if got := run(t, tt.code); got != tt.want {
			t.Errorf("%q = %q, want %q", tt.code, got, tt.want)
		}
	}
	if ops := allOps(t, tests[0].code); ops[ir.OpCopyToLocal] == 0 {
		t.Errorf("CopyToLocal にまとまっていない: %v", ops)
	}
}

// システム値 (『回数』『引数』) も融合命令の取得元になる (ir.SrcSpecial)。
func TestFuseSpecialSource(t *testing.T) {
	tests := []struct{ code, want string }{
		{"●テストとは\n\tS=0\n\t3回\n\t\tS=S+回数\n\tここまで\n\tSで戻る\nここまで\nテストを表示", "6"},
		// 『回数』を自分で数える (ベンチマークの Mandelbrot と同じ形)
		{"●テストとは\n\tS=0\n\t回数=0\n\t(回数<4)の間\n\t\tS=S+回数\n\t\t回数=回数+1\n\tここまで\n\tSで戻る\nここまで\nテストを表示", "6"},
		// 『引数』を添字で読む関数は、引数の配列を作ってもらえる
		{"●(AとBの)足すとは\n\t(引数[0]+引数[1])で戻る\nここまで\n(1と2の足す)を表示", "3"},
		{"●(AとBの)写すとは\n\tC=引数[1]\n\tCで戻る\nここまで\n(1と2の写す)を表示", "2"},
	}
	for _, tt := range tests {
		if got := run(t, tt.code); got != tt.want {
			t.Errorf("%q = %q, want %q", tt.code, got, tt.want)
		}
	}
	prog, err := vm.CompileProgram(tests[1].code, "main.nako3")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, fn := range prog.Funcs {
		for _, inst := range fn.Code {
			if inst.Op == ir.OpJumpIfNotBinaryAt || inst.Op == ir.OpJumpIfBinaryAt {
				if _, left, _, _ := ir.DecodeJumpBinaryAt(inst.C); left == ir.SrcSpecial {
					found = true
				}
			}
			if inst.Op == ir.OpLoadSpecial && ir.Special(inst.A) == ir.SpecialKaisu {
				t.Errorf("『回数』の読み出しが LoadSpecial のまま残っている")
			}
		}
	}
	if !found {
		t.Error("『回数<4』が SrcSpecial を使う分岐にまとまっていない")
	}
}

// --- Issue #602: IndexSetAt / Return 融合 ---

func TestFuseIndexSetAt602(t *testing.T) {
	tests := []struct{ code, want string }{
		{"A=[0,0,0,0]\nI=2\nA[I]=99\nA[2]を表示", "99"},
		{"A=[0,0,0]\nV=7\nI=1\nA[I]=V\nAを表示", "0,7,0"},
		{"A=[]\nA[3]=9\nA[3]を表示", "9"},
		{"D={}\nD[「k」]=5\nD[「k」]を表示", "5"},
		// 書き戻しが必要なケース: 未定義の変数へ添字代入で配列が作られる
		{"A[1]=42\nA[1]を表示", "42"},
		// Sieve の内側ループの形
		{"●(上限までの)個数とは\n\t合成数=[]\n\t候補=2\n\t((候補*候補)<=上限)の間\n\t\t倍数=候補*候補\n\t\t(倍数<=上限)の間\n\t\t\t合成数[倍数]=1\n\t\t\t倍数=倍数+候補\n\t\tここまで\n\t\t候補=候補+1\n\tここまで\n\t合成数を戻す\nここまで\n(10までの個数)を表示", ",,,,1,,1,,1,1,1"},
	}
	for _, tt := range tests {
		if got := run(t, tt.code); got != tt.want {
			t.Errorf("%q = %q, want %q", tt.code, got, tt.want)
		}
	}
	if ops := allOps(t, tests[0].code); ops[ir.OpIndexSetAt] == 0 {
		t.Errorf("IndexSetAt にまとまっていない: %v", ops)
	}
	if ops := allOps(t, tests[3].code); ops[ir.OpIndexSetAt] == 0 {
		t.Errorf("辞書代入が IndexSetAt にまとまっていない: %v", ops)
	}
}

func TestFuseReturnAt602(t *testing.T) {
	tests := []struct{ code, want string }{
		{"●(Nの)テストとは\n\tNで戻る\nここまで\n(5のテスト)を表示", "5"},
		{"●テストとは\n\t42で戻る\nここまで\nテストを表示", "42"},
		{"●テストとは\n\t「あ」で戻る\nここまで\nテストを表示", "あ"},
		{"G=3\n●テストとは\n\tGで戻る\nここまで\nテストを表示", "3"},
	}
	for _, tt := range tests {
		if got := run(t, tt.code); got != tt.want {
			t.Errorf("%q = %q, want %q", tt.code, got, tt.want)
		}
	}
	if ops := allOps(t, tests[0].code); ops[ir.OpReturnAt] == 0 {
		t.Errorf("ReturnAt にまとまっていない: %v", ops)
	}
}

func TestFuseBinaryAtReturn602(t *testing.T) {
	tests := []struct{ code, want string }{
		{"●(AとBの)テストとは\n\t(A+B)で戻る\nここまで\n(3と4のテスト)を表示", "7"},
		{"●(AとBの)テストとは\n\t(A&B)で戻る\nここまで\n(「あ」と「い」のテスト)を表示", "あい"},
		{"●(Aの)テストとは\n\t(A*3)で戻る\nここまで\n(5のテスト)を表示", "15"},
		// 非可換な演算で左右の取り違えを検出する
		{"●(AとBの)テストとは\n\t(A-B)で戻る\nここまで\n(10と3のテスト)を表示", "7"},
		{"●(AとBの)テストとは\n\t(A/B)で戻る\nここまで\n(10と2のテスト)を表示", "5"},
	}
	for _, tt := range tests {
		if got := run(t, tt.code); got != tt.want {
			t.Errorf("%q = %q, want %q", tt.code, got, tt.want)
		}
	}
	if ops := allOps(t, tests[0].code); ops[ir.OpBinaryAtReturn] == 0 {
		t.Errorf("BinaryAtReturn にまとまっていない: %v", ops)
	}
}

func TestFuseBinaryReturn602(t *testing.T) {
	// 左辺・右辺とも呼び出し結果 (Load ではない) の Binary;Return
	code := "●(Aの)二倍とは\n\t(A*2)で戻る\nここまで\n●(Aの)テストとは\n\t((Aの二倍)+(Aの二倍))で戻る\nここまで\n(3のテスト)を表示"
	if got, want := run(t, code), "12"; got != want {
		t.Errorf("%q = %q, want %q", code, got, want)
	}
	if ops := allOps(t, code); ops[ir.OpBinaryReturn] == 0 {
		t.Errorf("BinaryReturn にまとまっていない: %v", ops)
	}
	// BinaryReturn でも左右の順序が保たれること (非可換)
	codeNR := "●(Aの)三倍とは\n\t(A*3)で戻る\nここまで\n●(Aの)二倍とは\n\t(A*2)で戻る\nここまで\n●(Aの)テストとは\n\t((Aの三倍)-(Aの二倍))で戻る\nここまで\n(3のテスト)を表示"
	if got, want := run(t, codeNR), "3"; got != want {
		t.Errorf("BinaryReturn 非可換 = %q, want %q", got, want)
	}
	// Fibonacci の形: 再帰呼び出しどうしの和を直接戻す
	fib := "●(Nの)フィボとは\n\tもしN<=1ならばNで戻る\n\t(((N-1)のフィボ)+((N-2)のフィボ))で戻る\nここまで\n(15のフィボ)を表示"
	if got, want := run(t, fib), "610"; got != want {
		t.Errorf("fib = %q, want %q", got, want)
	}
	if ops := allOps(t, fib); ops[ir.OpBinaryReturn] == 0 {
		t.Errorf("fib の BinaryReturn がない: %v", ops)
	}
	if ops := allOps(t, fib); ops[ir.OpReturnAt] == 0 {
		t.Errorf("fib の ReturnAt (Nで戻る) がない: %v", ops)
	}
}
