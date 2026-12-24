package integration_test

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yabuki-shodai/yabuki-chain/internal/account"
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

func keyPair(t *testing.T) (string, ed25519.PrivateKey) {
	t.Helper()
	pub, key, err := crypto.GenerateKey()
	check(t, err)
	return hex.EncodeToString(pub), key
}

func wallet(t *testing.T) (string, ed25519.PrivateKey) {
	t.Helper()
	pub, key := keyPair(t)
	addr, err := crypto.Address(pub)
	check(t, err)
	return addr, key
}

func TestIndependentStores(t *testing.T) {
	admin, adminKey := wallet(t)
	alice, aliceKey := wallet(t)
	bob, bobKey := wallet(t)
	g := config.Genesis{Version: 1, ChainID: "local", AdminAddress: admin, Validators: make([]string, 3)}
	var keys [3]ed25519.PrivateKey
	for i := range keys {
		g.Validators[i], keys[i] = keyPair(t)
	}
	genesisPath := filepath.Join(t.TempDir(), "genesis.json")
	data, err := json.Marshal(g)
	check(t, err)
	check(t, os.WriteFile(genesisPath, data, 0600))

	// 各 DB は同じ設定ファイルを独立に読み込む。再起動時もハンドルと設定を作り直す。
	paths := []string{filepath.Join(t.TempDir(), "a.db"), filepath.Join(t.TempDir(), "b.db")}
	stores := make([]*storage.Store, len(paths))
	open := func() {
		t.Helper()
		for i, path := range paths {
			cfg, err := config.LoadGenesis(genesisPath)
			check(t, err)
			stores[i], err = storage.Open(path, cfg)
			check(t, err)
		}
	}
	closeStores := func() {
		for i, db := range stores {
			if db != nil {
				if err := db.Close(); err != nil {
					t.Error(err)
				}
				stores[i] = nil
			}
		}
	}
	t.Cleanup(closeStores)
	open()

	tip, state, err := blockchain.Genesis(g)
	check(t, err)
	verify := func() {
		t.Helper()
		for i, db := range stores {
			got, balances, err := db.Snapshot()
			check(t, err)
			if !reflect.DeepEqual(got, tip) || !maps.Equal(balances, state) || got.StateRoot != balances.Root() {
				t.Fatalf("DB %d の高さ %d でブロックまたは口座が不一致です %v %v", i, tip.Height, got, balances)
			}
			var sum uint64
			for _, a := range balances {
				sum += a.Balance
			}
			if sum != account.TotalSupply {
				t.Fatalf("DB %d の供給量が変化しました %d", i, sum)
			}
		}
	}
	verify()
	send := func(key ed25519.PrivateKey, to string, amount, nonce uint64) transaction.Transaction {
		t.Helper()
		tx, err := transaction.New(key, g.ChainID, to, amount, 10_000, nonce)
		check(t, err)
		return tx
	}
	history := []block.Block{tip}
	commit := func(proposer int, want account.State, txs ...transaction.Transaction) {
		t.Helper()
		b, err := blockchain.Build(g, tip, state, tip.Timestamp+5, txs, keys[proposer])
		check(t, err)
		if b.Validator != g.Validators[proposer] || b.Height != uint64(len(history)) {
			t.Fatal("提案者または高さが不正です")
		}
		for _, key := range keys {
			next, err := blockchain.ValidateProposal(g, tip, state, b)
			check(t, err)
			if !maps.Equal(next, want) {
				t.Fatalf("高さ %d の送金結果が不一致です %v", b.Height, next)
			}
			check(t, b.Approve(key))
		}
		for _, db := range stores {
			check(t, db.Append(b))
		}
		tip, state = b, want
		history = append(history, b)
		verify()
	}
	const supply = account.TotalSupply
	commit(0, account.State{
		admin: {Balance: supply - 100_000, Nonce: 1}, alice: {Balance: 100_000},
	}, send(adminKey, alice, 100_000, 0))
	first, second := send(aliceKey, bob, 20_000, 0), send(aliceKey, bob, 5_000, 1)
	if _, err := blockchain.Build(g, tip, state, 10, []transaction.Transaction{second, first}, keys[1]); err == nil {
		t.Fatal("Nonce が逆順のブロックを作成できました")
	}
	commit(1, account.State{
		admin: {Balance: supply - 80_000, Nonce: 1}, alice: {Balance: 55_000, Nonce: 2}, bob: {Balance: 25_000},
	}, first, second)

	closeStores()
	open()
	verify()
	for _, db := range stores {
		for _, want := range history {
			got, err := db.BlockByHeight(want.Height)
			check(t, err)
			indexed, err := db.BlockByHash(want.Hash)
			check(t, err)
			if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(indexed, want) {
				t.Fatalf("高さ %d の履歴が復元されませんでした", want.Height)
			}
			for _, tx := range want.Transactions {
				stored, err := db.Transaction(tx.Hash)
				check(t, err)
				if stored != tx {
					t.Fatal("取引の履歴が一致しません")
				}
			}
		}
		parent, restored, err := db.Snapshot()
		check(t, err)
		if _, err := blockchain.Build(g, parent, restored, 15, []transaction.Transaction{first}, keys[2]); err == nil {
			t.Fatal("再起動後に同じ送金を再実行できました")
		}
		if err := db.Append(tip); err == nil {
			t.Fatal("同じブロックを再び保存できました")
		}
	}
	verify()
	commit(2, account.State{
		admin: {Balance: supply - 70_000, Nonce: 1}, alice: {Balance: 60_000, Nonce: 2}, bob: {Balance: 10_000, Nonce: 1},
	}, send(bobKey, alice, 5_000, 0))
	commit(0, account.State{
		admin: {Balance: supply - 60_000, Nonce: 1}, alice: {Balance: 40_000, Nonce: 3}, bob: {Balance: 20_000, Nonce: 1},
	}, send(aliceKey, bob, 10_000, 2))
}
