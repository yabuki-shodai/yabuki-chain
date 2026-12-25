package blockchain

import (
	"crypto/ed25519"
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/yabuki-shodai/yabuki-chain/internal/account"
	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/config"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

func TestGenesis(t *testing.T) {
	g, err := config.LoadGenesis("../../configs/genesis.json")
	if err != nil {
		t.Fatal(err)
	}
	first, state, err := Genesis(g)
	if err != nil {
		t.Fatal(err)
	}
	const hash = "3454458cf94982b27c0ca9d0cac4cd1eebe469e145625fe26851757556c2558b"
	if first.Height != 0 || first.Hash != hash || first.StateRoot != state.Root() ||
		!maps.Equal(state, account.State{g.AdminAddress: {Balance: 2_100_000_000_000_000}}) {
		t.Fatalf("初期配布または Genesis の固定値が不一致です %v %v", first, state)
	}
	// 元ファイルとは項目順と空白が異なる設定を独立に読み込む。
	raw, err := json.Marshal(map[string]any{
		"admin_address": g.AdminAddress, "chain_id": g.ChainID, "version": g.Version,
		"timestamp": g.Timestamp, "validators": g.Validators,
	})
	if err != nil {
		t.Fatal(err)
	}
	other, err := config.ParseGenesis(raw)
	if err != nil {
		t.Fatal(err)
	}
	second, balance, err := Genesis(other)
	if err != nil || second.Hash != first.Hash || !maps.Equal(state, balance) {
		t.Fatalf("独立した初期化結果が一致しません %v", err)
	}
	if err := ValidateGenesis(g, second); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*block.Block){
		func(b *block.Block) { b.Height++ },
		func(b *block.Block) { b.Version++ },
		func(b *block.Block) { b.Timestamp++ },
		func(b *block.Block) { b.TransactionsRoot = "" },
		func(b *block.Block) { b.StateRoot = "" },
		func(b *block.Block) { b.PreviousHash = hash },
		func(b *block.Block) { b.Validator = g.Validators[0] },
		func(b *block.Block) { b.Signature = "extra" },
		func(b *block.Block) { b.Approvals = []block.Approval{{}} },
		func(b *block.Block) { b.Transactions = []transaction.Transaction{{}} },
	} {
		bad := first
		change(&bad)
		if ValidateGenesis(g, bad) == nil {
			t.Fatalf("Genesis のフィールド改変を受理しました %v", bad)
		}
	}
	for _, change := range []func(*config.Genesis){
		func(c *config.Genesis) { c.ChainID = "other" },
		func(c *config.Genesis) { c.Timestamp++ },
		func(c *config.Genesis) { c.AdminAddress = "ybk" + c.Validators[0] },
		func(c *config.Genesis) { c.Validators[0], c.Validators[2] = c.Validators[2], c.Validators[0] },
		func(c *config.Genesis) { c.Validators[1] = crypto.Hash("other") },
	} {
		changed := g
		changed.Validators = slices.Clone(g.Validators)
		change(&changed)
		if b, _, err := Genesis(changed); err != nil || b.Hash == hash {
			t.Fatalf("設定変更を反映できません %v %v", changed, err)
		}
	}
	g.Validators = nil
	if _, _, err := Genesis(g); err == nil {
		t.Fatal("無効な設定を受理しました")
	}
}

func newKey(t *testing.T) (string, ed25519.PrivateKey) {
	t.Helper()
	_, private, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err := crypto.PublicKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return key, private
}

func TestProposal(t *testing.T) {
	g := config.Genesis{Version: 1, ChainID: "local", Validators: make([]string, 3)}
	keys := make([]ed25519.PrivateKey, 3)
	for i := range keys {
		g.Validators[i], keys[i] = newKey(t)
	}
	public, admin := newKey(t)
	var err error
	g.AdminAddress, err = crypto.Address(public)
	if err != nil {
		t.Fatal(err)
	}
	parent, state, err := Genesis(g)
	if err != nil {
		t.Fatal(err)
	}
	original := maps.Clone(state)
	to, err := crypto.Address(g.Validators[1])
	if err != nil {
		t.Fatal(err)
	}
	tx, err := transaction.New(admin, g.ChainID, to, 20, transaction.MinFee, 0)
	if err != nil {
		t.Fatal(err)
	}
	txs := []transaction.Transaction{tx}
	b, err := Build(g, parent, state, 1, txs, keys[0])
	if err != nil {
		t.Fatal(err)
	}
	want := account.State{g.AdminAddress: {Balance: account.TotalSupply - 20, Nonce: 1}, to: {Balance: 20}}
	for _, key := range keys {
		next, err := ValidateProposal(g, parent, state, b)
		if err != nil || !maps.Equal(next, want) {
			t.Fatalf("提案の再実行結果が不正です %v %v", next, err)
		}
		if _, err := Apply(g, parent, state, b); err == nil {
			t.Fatal("承認が揃う前に確定しました")
		}
		if ValidateHeader(g, parent, b) == nil {
			t.Fatal("承認不足のヘッダを受理しました")
		}
		if err := b.Approve(key); err != nil {
			t.Fatal(err)
		}
	}
	if err := ValidateHeader(g, parent, b); err != nil {
		t.Fatal(err)
	}
	next, err := Apply(g, parent, state, b)
	if err != nil || !maps.Equal(next, want) {
		t.Fatalf("確定残高が不正です %v %v", next, err)
	}
	if _, err := Build(g, b, next, 2, nil, keys[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(g, b, next, 2, nil, keys[0]); err == nil {
		t.Fatal("提案者の連続提案が通りました")
	}
	for _, inputs := range [][]transaction.Transaction{{tx, tx}, make([]transaction.Transaction, block.MaxTransactions+1)} {
		if _, err := Build(g, parent, state, 1, inputs, keys[0]); err == nil {
			t.Fatal("重複または件数超過の取引を含む提案が通りました")
		}
	}
	reject := func(label string, p block.Block, s account.State, candidate block.Block) {
		t.Helper()
		if got, err := ValidateProposal(g, p, s, candidate); err == nil || got != nil {
			t.Errorf("%s を受理しました", label)
		}
	}
	badParent := parent
	badParent.Hash = crypto.Hash("other")
	reject("異なる Genesis", badParent, state, b)
	reject("不正な親状態", parent, next, b)
	bad := b
	bad.Signature = ""
	reject("署名の欠落", parent, state, bad)
	if ValidateHeader(g, parent, bad) == nil {
		t.Fatal("提案署名のないヘッダを受理しました")
	}
	bad = b
	bad.Transactions = slices.Clone(txs)
	bad.Transactions[0].Amount++
	reject("送金内容の改変", parent, state, bad)
	// 取引 ID が同じでも、送金内容の改変は状態遷移の検証で判明する。
	if err := ValidateHeader(g, parent, bad); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(g, parent, state, bad); err == nil {
		t.Fatal("送金内容を改変したブロックを確定しました")
	}
	bad = b
	bad.Approvals = nil
	for _, key := range []ed25519.PrivateKey{keys[0], keys[1], admin} {
		if err := bad.Approve(key); err != nil {
			t.Fatal(err)
		}
	}
	reject("未登録の承認者", parent, state, bad)
	if ValidateHeader(g, parent, bad) == nil {
		t.Fatal("未登録の承認者を含むヘッダを受理しました")
	}
	for _, test := range []struct {
		label string
		key   ed25519.PrivateKey
		root  string
	}{
		{"未登録の提案者", admin, b.StateRoot},
		{"順番違い", keys[2], b.StateRoot},
		{"不正な状態ルート", keys[0], parent.StateRoot},
	} {
		candidate, err := block.New(parent, 1, test.root, txs, test.key)
		if err != nil {
			t.Fatal(err)
		}
		reject(test.label, parent, state, candidate)
	}
	if !maps.Equal(state, original) {
		t.Fatal("親の状態を変更しました")
	}
}
