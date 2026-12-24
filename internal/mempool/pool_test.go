package mempool

import (
	"crypto/ed25519"
	"encoding/hex"
	"maps"
	"slices"
	"testing"

	"github.com/yabuki-shodai/yabuki-chain/internal/account"
	"github.com/yabuki-shodai/yabuki-chain/internal/config"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

const cost = transaction.MinFee + 1

func wallet(t *testing.T) (ed25519.PrivateKey, string) {
	t.Helper()
	pub, private, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	addr, err := crypto.Address(hex.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	return private, addr
}

func transfer(t *testing.T, key ed25519.PrivateKey, to string, nonce uint64) transaction.Transaction {
	t.Helper()
	tx, err := transaction.New(key, "test", to, 1, transaction.MinFee, nonce)
	if err != nil {
		t.Fatal(err)
	}
	return tx
}

func TestAdd(t *testing.T) {
	key, sender := wallet(t)
	_, admin := wallet(t)
	p := New(config.Genesis{ChainID: "test", AdminAddress: admin})
	s := account.State{sender: {Balance: 2 * cost}}
	initial := maps.Clone(s)
	first := transfer(t, key, admin, 0)
	second := transfer(t, key, admin, 1)
	bad := first
	bad.Amount++
	if p.Add(bad, s) == nil || p.Add(second, s) == nil {
		t.Fatal("改変または飛び越しを受理しました")
	}
	if err := p.Add(first, s); err != nil {
		t.Fatal(err)
	}
	if p.Add(first, s) == nil {
		t.Fatal("同じ取引を再受理しました")
	}
	if err := p.Add(second, s); err != nil {
		t.Fatal(err)
	}
	if p.Add(transfer(t, key, admin, 2), s) == nil {
		t.Fatal("累積残高を超える送金を受理しました")
	}
	got := p.Pending()
	want := []transaction.Transaction{first, second}
	if !slices.Equal(got, want) || !maps.Equal(initial, s) {
		t.Fatal("受理順または確定状態が変化しました")
	}
	got[0].Amount++
	if !slices.Equal(p.Pending(), want) {
		t.Fatal("呼び出し元の変更が反映されました")
	}
}

func TestRecheck(t *testing.T) {
	key, sender := wallet(t)
	recipientKey, recipient := wallet(t)
	_, admin := wallet(t)
	g := config.Genesis{ChainID: "test", AdminAddress: admin}
	p := New(g)
	s := account.State{sender: {Balance: 2 * cost}, recipient: {Balance: cost - 2}}
	first := transfer(t, key, recipient, 0)
	second := transfer(t, key, recipient, 1)
	dependent := transfer(t, recipientKey, admin, 0)
	for _, tx := range []transaction.Transaction{first, second, dependent} {
		if err := p.Add(tx, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Apply(first, g.ChainID, admin); err != nil {
		t.Fatal(err)
	}
	p.Recheck(s)
	if !slices.Equal(p.Pending(), []transaction.Transaction{second, dependent}) || p.Add(first, s) == nil {
		t.Fatal("確定済みの取引だけを除外できませんでした")
	}
	// 別の送金が確定すると、予定した入金に依存する送金も実行できなくなる。
	if err := s.Apply(transfer(t, key, admin, 1), g.ChainID, admin); err != nil {
		t.Fatal(err)
	}
	p.Recheck(s)
	if len(p.Pending()) != 0 || p.Add(dependent, s) == nil {
		t.Fatal("無効になった入金が残っています")
	}
}

func TestCapacity(t *testing.T) {
	key, sender := wallet(t)
	_, admin := wallet(t)
	p := New(config.Genesis{ChainID: "test", AdminAddress: admin})
	s := account.State{sender: {Balance: (Capacity + 1) * cost}}
	for i := 0; i < Capacity; i++ {
		if err := p.Add(transfer(t, key, admin, uint64(i)), s); err != nil {
			t.Fatal(err)
		}
	}
	next := transfer(t, key, admin, Capacity)
	if p.Add(next, s) == nil || len(p.Pending()) != Capacity {
		t.Fatal("容量を超過しました")
	}
	if err := s.Apply(p.Pending()[0], "test", admin); err != nil {
		t.Fatal(err)
	}
	p.Recheck(s)
	if err := p.Add(next, s); err != nil {
		t.Fatal(err)
	}
}
