package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/account"
	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/localnet"
	"github.com/yabuki-shodai/yabuki-chain/internal/network"
	"github.com/yabuki-shodai/yabuki-chain/internal/node"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

func await(t *testing.T, label string, ready func() bool) {
	t.Helper()
	until := time.Now().Add(15 * time.Second)
	for !ready() {
		if time.Now().After(until) {
			t.Fatalf("%s を時間内に確認できませんでした", label)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// 3ポートを同時に予約し、各ノードの待受先が重ならないようにする。
func loopback(t *testing.T) [3]string {
	t.Helper()
	var addrs [3]string
	for i := range addrs {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		check(t, err)
		defer l.Close()
		addrs[i] = fmt.Sprintf("/ip4/127.0.0.1/tcp/%d", l.Addr().(*net.TCPAddr).Port)
	}
	return addrs
}

type validator struct {
	db     *storage.Store
	node   *node.Node
	tr     *network.Transport
	cancel context.CancelFunc
	done   chan error
}

func (v *validator) run() {
	ctx, cancel := context.WithCancel(context.Background())
	v.cancel = cancel
	v.done = make(chan error, 1)
	go func() { v.done <- v.node.Run(ctx, v.tr) }()
}

func (v *validator) stop(t *testing.T) {
	t.Helper()
	if v.db == nil {
		return
	}
	if v.cancel != nil {
		v.cancel()
		select {
		case err := <-v.done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("ノードが停止しません")
		}
	}
	if v.tr != nil {
		if err := v.tr.Close(); err != nil {
			t.Error(err)
		}
	}
	if err := v.db.Close(); err != nil {
		t.Error(err)
	}
	v.db = nil
}

func TestThreeValidators(t *testing.T) {
	root := t.TempDir()
	check(t, localnet.Init(root))
	public := filepath.Join(root, "public")
	data, err := os.ReadFile(filepath.Join(public, "demo.json"))
	check(t, err)
	var tx transaction.Transaction
	check(t, json.Unmarshal(data, &tx))
	addrs := loopback(t)
	start := func(i int) *validator {
		t.Helper()
		dir := filepath.Join(root, fmt.Sprintf("node%d", i+1))
		cfg, err := localnet.Load(public, dir, i+1)
		check(t, err)
		db, err := storage.Open(filepath.Join(dir, "chain.db"), cfg.Genesis)
		check(t, err)
		v := &validator{db: db}
		t.Cleanup(func() { v.stop(t) })
		genesis, err := db.BlockByHeight(0)
		check(t, err)
		var seeds []string
		for j, key := range cfg.Peers {
			if j != i {
				id, err := network.PublicID(key)
				check(t, err)
				seeds = append(seeds, addrs[j]+"/p2p/"+id)
			}
		}
		v.node, err = node.New(cfg.Genesis, db, cfg.Validator, time.Second)
		check(t, err)
		v.tr, err = network.New(context.Background(), cfg.Identity, addrs[i], seeds, genesis.Hash, v.node.Handle)
		check(t, err)
		return v
	}
	a, b, c := start(0), start(1), start(2)
	connected := func() bool {
		return len(a.tr.Peers()) == 2 && len(b.tr.Peers()) == 2 && len(c.tr.Peers()) == 2
	}
	await(t, "3台の相互接続", connected)
	// 提案者のループ開始前に、3台目から署名済みの送金を配信する。
	check(t, c.node.Submit(tx))
	c.run()
	await(t, "他の2台の Mempool への配信", func() bool {
		return slices.Contains(a.node.Pending(), tx) && slices.Contains(b.node.Pending(), tx)
	})
	a.run()
	want := account.State{
		tx.From: {Balance: account.TotalSupply - tx.Amount, Nonce: 1},
		tx.To:   {Balance: tx.Amount},
	}
	confirmed := func(v *validator, height uint64) block.Block {
		t.Helper()
		await(t, fmt.Sprintf("高さ %d の確定", height), func() bool {
			tip, state, err := v.db.Snapshot()
			check(t, err)
			return tip.Height >= height && maps.Equal(state, want) && len(v.node.Pending()) == 0
		})
		got, err := v.db.BlockByHeight(height)
		check(t, err)
		if got.Height != height || len(got.Approvals) != 3 || got.StateRoot != want.Root() {
			t.Fatalf("高さ %d の承認または状態が不正です", height)
		}
		return got
	}
	first := confirmed(a, 1)
	if !slices.Equal(first.Transactions, []transaction.Transaction{tx}) || confirmed(c, 1).Hash != first.Hash {
		t.Fatal("送金を含むブロックが一致しません")
	}

	// 2台目はここまで要求の応答だけを行う。次の提案より先に3台目を停止できる。
	c.stop(t)
	await(t, "3台目の切断", func() bool { return len(a.tr.Peers()) == 1 && len(b.tr.Peers()) == 1 })
	b.run()
	if confirmed(b, 1).Hash != first.Hash {
		t.Fatal("2台目が異なるブロックを保存しました")
	}
	var candidate string
	await(t, "2台の署名後も未確定の同一候補", func() bool {
		left, _, x, err := a.db.SigningSnapshot()
		check(t, err)
		right, _, y, err := b.db.SigningSnapshot()
		check(t, err)
		if left.Height != 1 || right.Height != 1 {
			t.Fatal("3台目の停止中に確定しました")
		}
		if x == nil || y == nil || x.Height != 2 || x.Hash != y.Hash {
			return false
		}
		candidate = x.Hash
		return true
	})

	c = start(2)
	if confirmed(c, 1).Hash != first.Hash {
		t.Fatal("再起動後に最初のブロックが変わりました")
	}
	await(t, "3台目の再接続", connected)
	c.run()
	for _, v := range []*validator{a, b, c} {
		if confirmed(v, 2).Hash != candidate {
			t.Fatal("再接続後の確定ブロックが停止中の署名候補と一致しません")
		}
	}
}
