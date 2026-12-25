package poa

import (
	"crypto/ed25519"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/blockchain"
	"github.com/yabuki-shodai/yabuki-chain/internal/config"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) (config.Genesis, []ed25519.PrivateKey, string) {
	t.Helper()
	g := config.Genesis{Version: 1, ChainID: "poa"}
	var keys []ed25519.PrivateKey
	for range 3 {
		_, key, err := crypto.GenerateKey()
		check(t, err)
		pub, err := crypto.PublicKey(key)
		check(t, err)
		keys = append(keys, key)
		g.Validators = append(g.Validators, pub)
	}
	address, err := crypto.Address(g.Validators[0])
	check(t, err)
	g.AdminAddress = address
	return g, keys, filepath.Join(t.TempDir(), "node.db")
}

func TestResumeProposalAndCommit(t *testing.T) {
	g, keys, path := setup(t)
	s, err := storage.Open(path, g)
	check(t, err)
	e, err := New(g, s, keys[0])
	check(t, err)
	tx, err := transaction.New(keys[0], g.ChainID, g.AdminAddress, 1, transaction.MinFee, 0)
	check(t, err)
	b, err := e.Propose(5, []transaction.Transaction{tx})
	check(t, err)
	if len(b.Approvals) != 1 || b.Approvals[0].Validator != g.Validators[0] {
		t.Fatal("提案者の承認がありません")
	}
	if err := e.Commit(b); err == nil {
		t.Fatal("全員の承認なしで確定しました")
	}
	check(t, s.Close())
	s, err = storage.Open(path, g)
	check(t, err)
	defer s.Close()
	e, err = New(g, s, keys[0])
	check(t, err)
	resumed, err := e.Propose(10, nil)
	check(t, err)
	if !reflect.DeepEqual(b, resumed) {
		t.Fatal("再起動で署名対象が変わりました")
	}
	for _, k := range keys[1:] {
		check(t, b.Approve(k))
	}
	check(t, e.Commit(b))
	if _, err := e.Vote(b); err == nil {
		t.Fatal("確定済みの高さに署名しました")
	}
	if _, err := e.Propose(10, nil); err == nil {
		t.Fatal("順番を無視して提案しました")
	}
	next, err := New(g, s, keys[1])
	check(t, err)
	if _, err := next.Propose(10, nil); err != nil {
		t.Fatal(err)
	}
}

func TestVoteAfterRestart(t *testing.T) {
	g, keys, path := setup(t)
	s, err := storage.Open(path, g)
	check(t, err)
	_, outsider, err := crypto.GenerateKey()
	check(t, err)
	if _, err := New(g, s, outsider); err == nil {
		t.Fatal("未登録のバリデータを受理しました")
	}
	e, err := New(g, s, keys[1])
	check(t, err)
	parent, state, err := s.Snapshot()
	check(t, err)
	b, err := blockchain.Build(g, parent, state, 5, nil, keys[0])
	check(t, err)
	other, err := blockchain.Build(g, parent, state, 6, nil, keys[0])
	check(t, err)
	invalid := other
	invalid.Signature = ""
	if _, err := e.Vote(invalid); err == nil {
		t.Fatal("提案者署名なしで承認しました")
	}
	invalid, err = block.New(parent, 5, crypto.Hash("bad-state"), nil, keys[0])
	check(t, err)
	if _, err := e.Vote(invalid); err == nil {
		t.Fatal("状態ルートが不正な提案を承認しました")
	}
	vote, err := e.Vote(b)
	check(t, err)
	check(t, s.Close())
	s, err = storage.Open(path, g)
	check(t, err)
	defer s.Close()
	e, err = New(g, s, keys[1])
	check(t, err)
	if _, err := e.Vote(other); err == nil {
		t.Fatal("再起動後に同じ高さの別の候補を承認しました")
	}
	for _, k := range keys {
		check(t, other.Approve(k))
	}
	if err := e.Commit(other); err == nil {
		t.Fatal("保存済みの署名候補と異なるブロックを確定しました")
	}
	again, err := e.Vote(b)
	check(t, err)
	if vote != again {
		t.Fatal("再起動で承認が変わりました")
	}
}

func TestConcurrentVote(t *testing.T) {
	g, keys, path := setup(t)
	s, err := storage.Open(path, g)
	check(t, err)
	defer s.Close()
	e, err := New(g, s, keys[1])
	check(t, err)
	parent, state, err := s.Snapshot()
	check(t, err)
	results := make(chan error, 2)
	for i := range 2 {
		b, err := blockchain.Build(g, parent, state, int64(5+i), nil, keys[0])
		check(t, err)
		go func() {
			_, err := e.Vote(b)
			results <- err
		}()
	}
	if a, b := <-results, <-results; (a == nil) == (b == nil) {
		t.Fatalf("競合候補への署名結果が不正です %v %v", a, b)
	}
}
