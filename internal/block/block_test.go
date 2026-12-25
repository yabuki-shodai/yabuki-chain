package block

import (
	"crypto/ed25519"
	"math"
	"testing"

	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

func key(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, private, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return private
}

func TestTransactionsRoot(t *testing.T) {
	txs := []transaction.Transaction{{Hash: "a"}, {Hash: "b"}, {Hash: "c"}}
	a, b, c := crypto.Hash("leaf", "a"), crypto.Hash("leaf", "b"), crypto.Hash("leaf", "c")
	want := crypto.Hash("node", crypto.Hash("node", a, b), crypto.Hash("node", c, c))
	if TransactionsRoot(nil) != crypto.Hash("empty") || TransactionsRoot(txs[:1]) != a || TransactionsRoot(txs) != want {
		t.Fatal("取引ルートが仕様と一致しません")
	}
	txs[0], txs[1] = txs[1], txs[0]
	if TransactionsRoot(txs) == want {
		t.Fatal("取引順の変更を検出できません")
	}
}

func TestProposal(t *testing.T) {
	parent := Block{Hash: crypto.Hash("parent")}
	txs := []transaction.Transaction{{Hash: crypto.Hash("tx")}}
	private := key(t)
	state := crypto.Hash("state")
	b, err := New(parent, 1, state, txs, private)
	if err != nil {
		t.Fatal(err)
	}
	want := crypto.Hash("block", "1", "1", "1", parent.Hash, TransactionsRoot(txs), state, b.Validator)
	txs[0].Hash = ""
	if b.Hash != want || b.Validate(parent) != nil {
		t.Fatal("提案の検証に失敗しました")
	}
	if b.Approve(nil) == nil || len(b.Approvals) != 0 {
		t.Fatal("不正な秘密鍵で承認できました")
	}
	if err := b.Approve(private); err != nil {
		t.Fatal(err)
	}
	if b.Approve(private) == nil || len(b.Approvals) != 1 {
		t.Fatal("重複承認が追加されました")
	}
	for i := 0; i < 2; i++ {
		if err := b.Approve(key(t)); err != nil {
			t.Fatal(err)
		}
	}
	if b.Approve(key(t)) == nil || len(b.Approvals) != 3 || b.Hash != want || b.Validate(parent) != nil {
		t.Fatal("承認数、ハッシュまたは確定時の検証が不正です")
	}
	for _, a := range b.Approvals {
		if !crypto.Verify(a.Validator, crypto.Hash("approval", want), a.Signature) {
			t.Fatal("承認署名の対象が異なります")
		}
	}
	b.Approvals = append(b.Approvals, b.Approvals[0])
	if b.Validate(parent) == nil {
		t.Fatal("上限超過の承認を受理しました")
	}
}

func TestInvalidProposal(t *testing.T) {
	parent := Block{Hash: crypto.Hash("parent"), Timestamp: 1}
	private := key(t)
	other := key(t)
	for name, change := range map[string]func(*Block){
		"版":     func(b *Block) { b.Version++ },
		"高さ":    func(b *Block) { b.Height++ },
		"時刻":    func(b *Block) { b.Timestamp-- },
		"親":     func(b *Block) { b.PreviousHash = crypto.Hash("other") },
		"取引":    func(b *Block) { b.Transactions[0].Hash = crypto.Hash("other") },
		"取引ルート": func(b *Block) { b.TransactionsRoot = crypto.Hash("other") },
		"状態":    func(b *Block) { b.StateRoot = crypto.Hash("other") },
		"提案者":   func(b *Block) { b.Validator = "" },
		"署名":    func(b *Block) { b.Signature = b.Approvals[0].Signature },
		"承認署名":  func(b *Block) { b.Approvals[0].Signature = b.Signature },
		"重複承認":  func(b *Block) { b.Approvals = append(b.Approvals, b.Approvals[0]) },
		"ハッシュ":  func(b *Block) { b.Hash = crypto.Hash("other") },
	} {
		t.Run(name, func(t *testing.T) {
			txs := []transaction.Transaction{{Hash: crypto.Hash("tx")}}
			b, err := New(parent, 2, crypto.Hash("state"), txs, private)
			if err != nil {
				t.Fatal(err)
			}
			if err := b.Approve(private); err != nil {
				t.Fatal(err)
			}
			change(&b)
			if b.Validate(parent) == nil || b.Approve(other) == nil {
				t.Fatal("改変を検出できません")
			}
		})
	}
}

func TestLimits(t *testing.T) {
	parent := Block{Hash: crypto.Hash("parent"), Height: math.MaxUint64 - 1}
	state := crypto.Hash("state")
	private := key(t)
	txs := make([]transaction.Transaction, MaxTransactions+1)
	for i := range txs {
		txs[i].Hash = crypto.Hash("tx", crypto.Uint(uint64(i)))
	}
	b, err := New(parent, 1, state, txs[:MaxTransactions], private)
	if err != nil || b.Validate(parent) != nil {
		t.Fatalf("上限値の提案に失敗しました %v", err)
	}
	for _, tc := range []struct {
		parent Block
		time   int64
		state  string
		txs    []transaction.Transaction
	}{
		{b, 2, state, nil},
		{parent, 1, state, txs},
		{parent, 0, state, nil},
		{parent, -1, state, nil},
		{parent, 1, "", nil},
		{Block{}, 1, state, nil},
		{parent, 1, state, []transaction.Transaction{{}}},
	} {
		if _, err := New(tc.parent, tc.time, tc.state, tc.txs, private); err == nil {
			t.Error("不正な提案を生成できました")
		}
	}
}
