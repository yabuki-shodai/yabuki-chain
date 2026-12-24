package storage

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"reflect"
	"testing"

	bolt "go.etcd.io/bbolt"

	"github.com/yabuki-shodai/yabuki-chain/internal/account"
	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/blockchain"
	"github.com/yabuki-shodai/yabuki-chain/internal/config"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (config.Genesis, block.Block) {
	t.Helper()
	g := config.Genesis{Version: 1, ChainID: "test"}
	keys := make([]ed25519.PrivateKey, 3)
	for i := range keys {
		_, key, err := crypto.GenerateKey()
		requireOK(t, err)
		pub, err := crypto.PublicKey(key)
		requireOK(t, err)
		keys[i] = key
		g.Validators = append(g.Validators, pub)
	}
	admin, err := crypto.Address(g.Validators[0])
	requireOK(t, err)
	g.AdminAddress = admin
	to, err := crypto.Address(g.Validators[1])
	requireOK(t, err)
	tx, err := transaction.New(keys[0], g.ChainID, to, 123, transaction.MinFee, 0)
	requireOK(t, err)
	parent, initial, err := blockchain.Genesis(g)
	requireOK(t, err)
	b, err := blockchain.Build(g, parent, initial, 5, []transaction.Transaction{tx}, keys[0])
	requireOK(t, err)
	for _, k := range keys {
		requireOK(t, b.Approve(k))
	}
	return g, b
}

func TestReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chain.db")
	g, b := fixture(t)
	s, err := Open(path, g)
	requireOK(t, err)
	first, initial, err := blockchain.Genesis(g)
	requireOK(t, err)
	tip, state, err := s.Snapshot()
	requireOK(t, err)
	if !reflect.DeepEqual(tip, first) || !maps.Equal(state, initial) {
		t.Fatal("初期状態が Genesis と一致しません")
	}
	g.Validators[0], g.Validators[1] = g.Validators[1], g.Validators[0]
	requireOK(t, s.Append(b))
	requireOK(t, s.Close())
	if wrong, err := Open(path, g); err == nil {
		wrong.Close()
		t.Fatal("異なる Genesis で起動しました")
	}
	g.Validators[0], g.Validators[1] = g.Validators[1], g.Validators[0]
	s, err = Open(path, g)
	requireOK(t, err)
	defer s.Close()
	tip, state, err = s.Snapshot()
	requireOK(t, err)
	tx := b.Transactions[0]
	expected := account.Account{Balance: account.TotalSupply - tx.Amount, Nonce: 1}
	if !reflect.DeepEqual(tip, b) || state[g.AdminAddress] != expected || state[tx.To].Balance != tx.Amount {
		t.Fatal("再起動後の先端と残高が不正です")
	}
	delete(state, g.AdminAddress)
	tip.Transactions[0].Amount++
	a, err := s.Account(g.AdminAddress)
	requireOK(t, err)
	tr, err := s.Transaction(tx.Hash)
	requireOK(t, err)
	byHeight, err := s.BlockByHeight(b.Height)
	requireOK(t, err)
	byHash, err := s.BlockByHash(b.Hash)
	requireOK(t, err)
	if a != expected || tx != tr || !reflect.DeepEqual(byHeight, b) || !reflect.DeepEqual(byHash, b) {
		t.Fatal("保存内容と検索結果が一致しません")
	}
}

func TestAtomicAppend(t *testing.T) {
	g, b := fixture(t)
	s, err := Open(filepath.Join(t.TempDir(), "chain.db"), g)
	requireOK(t, err)
	defer s.Close()
	tx := b.Transactions[0]
	missingApproval := b
	missingApproval.Approvals = b.Approvals[:2]
	if err := s.Append(missingApproval); err == nil {
		t.Fatal("承認不足のブロックを保存しました")
	}
	if _, err := s.Transaction(tx.Hash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未保存の取引の検索結果が不正です %v", err)
	}
	// 索引の書き込み後に取引の重複でエラーにし、先行する書き込みも取り消す。
	requireOK(t, s.db.Update(func(dbtx *bolt.Tx) error {
		return write(dbtx, transactions, []byte(tx.Hash), tx)
	}))
	if err := s.Append(b); err == nil {
		t.Fatal("取引を上書きしました")
	}
	_, hErr := s.BlockByHeight(1)
	_, bErr := s.BlockByHash(b.Hash)
	_, aErr := s.Account(tx.To)
	for _, err := range []error{hErr, bErr, aErr} {
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("未確定データの検索結果が不正です %v", err)
		}
	}
	tip, state, err := s.Snapshot()
	requireOK(t, err)
	if tip.Height != 0 || state[g.AdminAddress].Balance != account.TotalSupply {
		t.Fatal("失敗した追加で先端または残高が変化しました")
	}
}

func TestRejectDamagedTransaction(t *testing.T) {
	g, b := fixture(t)
	s, err := Open(filepath.Join(t.TempDir(), "chain.db"), g)
	requireOK(t, err)
	defer s.Close()
	requireOK(t, s.Append(b))
	tr := b.Transactions[0]
	corrupt := tr
	corrupt.Amount++
	data, err := json.Marshal(corrupt)
	requireOK(t, err)
	requireOK(t, s.db.Update(func(tx *bolt.Tx) error {
		if err := write(tx, transactions, []byte(b.Hash), tr); err != nil {
			return err
		}
		return tx.Bucket([]byte(transactions)).Put([]byte(tr.Hash), data)
	}))
	for _, key := range []string{b.Hash, tr.Hash} {
		got, err := s.Transaction(key)
		if err == nil || errors.Is(err, ErrNotFound) || got != (transaction.Transaction{}) {
			t.Fatalf("不正な保存データを検知できませんでした %v %v", got, err)
		}
	}
}

func TestConcurrentAppend(t *testing.T) {
	g, b := fixture(t)
	s, err := Open(filepath.Join(t.TempDir(), "chain.db"), g)
	requireOK(t, err)
	defer s.Close()
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- s.Append(b) }()
	}
	if a, b := <-results, <-results; (a == nil) == (b == nil) {
		t.Fatalf("同じ高さの追加が1回だけ成功しませんでした %v %v", a, b)
	}
}

func TestRejectDamagedStore(t *testing.T) {
	g, b := fixture(t)
	for name, damage := range map[string]func(*bolt.Tx) error{
		"承認不足": func(tx *bolt.Tx) error {
			incomplete := b
			incomplete.Approvals = b.Approvals[:2]
			data, err := json.Marshal(incomplete)
			if err != nil {
				return err
			}
			return tx.Bucket([]byte(blocks)).Put(heightKey(b.Height), data)
		},
		"状態不一致": func(tx *bolt.Tx) error {
			return tx.Bucket([]byte(accounts)).Delete([]byte(g.AdminAddress))
		},
		"取引欠落": func(tx *bolt.Tx) error {
			return tx.Bucket([]byte(transactions)).Delete([]byte(b.Transactions[0].Hash))
		},
		"起点欠落": func(tx *bolt.Tx) error {
			return tx.Bucket([]byte(blocks)).Delete(heightKey(0))
		},
		"索引欠落": func(tx *bolt.Tx) error { return tx.DeleteBucket([]byte(heights)) },
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "chain.db")
			s, err := Open(path, g)
			requireOK(t, err)
			requireOK(t, s.Append(b))
			requireOK(t, s.db.Update(damage))
			requireOK(t, s.Close())
			if db, err := Open(path, g); err == nil {
				db.Close()
				t.Fatal("破損した DB で起動しました")
			}
		})
	}
}
