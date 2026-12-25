package node

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/blockchain"
	"github.com/yabuki-shodai/yabuki-chain/internal/config"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

type local map[string]*Node

func (l local) Peers() []string {
	var ids []string
	for id := range l {
		ids = append(ids, id)
	}
	return ids
}

func (l local) Call(ctx context.Context, peer string, data []byte) ([]byte, error) {
	if l[peer] == nil {
		return nil, errors.New("切断中")
	}
	return l[peer].Handle("sender", data)
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) (config.Genesis, []ed25519.PrivateKey, []*Node) {
	t.Helper()
	g := config.Genesis{Version: 1, ChainID: "test", Timestamp: time.Now().Unix() - 100}
	var keys []ed25519.PrivateKey
	for range 3 {
		_, key, err := crypto.GenerateKey()
		check(t, err)
		pub, err := crypto.PublicKey(key)
		check(t, err)
		keys = append(keys, key)
		g.Validators = append(g.Validators, pub)
	}
	admin, err := crypto.Address(g.Validators[0])
	check(t, err)
	g.AdminAddress = admin
	var nodes []*Node
	for _, k := range keys {
		store, err := storage.Open(filepath.Join(t.TempDir(), "node.db"), g)
		check(t, err)
		t.Cleanup(func() { check(t, store.Close()) })
		n, err := New(g, store, k, time.Second)
		check(t, err)
		nodes = append(nodes, n)
	}
	return g, keys, nodes
}

func TestRetryProposalAndSync(t *testing.T) {
	ctx := context.Background()
	g, keys, nodes := setup(t)
	a, b, c := nodes[0], nodes[1], nodes[2]
	tx, err := transaction.New(keys[0], g.ChainID, g.AdminAddress, 1, transaction.MinFee, 0)
	check(t, err)
	check(t, b.Submit(tx))
	if b.Submit(tx) == nil {
		t.Fatal("重複取引を受け付けました")
	}
	for range 2 {
		_, err = call(ctx, local{"a": a}, "a", message{Kind: "txs", Transactions: b.Pending()}, "ack")
		check(t, err)
	}
	if len(a.Pending()) != 1 {
		t.Fatal("重複配信で件数が不正になりました")
	}
	peers := local{"b": b, "c": nil}
	check(t, a.propose(ctx, peers, peers.Peers()))
	_, _, candidate, err := a.store.SigningSnapshot()
	check(t, err)
	if candidate == nil || a.head().Height != 0 {
		t.Fatal("承認待ちの候補が保持されていません")
	}
	peers["c"] = c
	check(t, a.propose(ctx, peers, peers.Peers()))
	for _, node := range []*Node{b, c} {
		check(t, node.syncFrom(ctx, local{"a": a}, "a"))
	}
	for _, node := range nodes {
		if node.head().Hash != candidate.Hash || len(node.Pending()) != 0 {
			t.Fatal("確定後のブロックまたは未確定取引が不一致です")
		}
	}
}

func TestSyncMultipleBlocks(t *testing.T) {
	g, keys, nodes := setup(t)
	src, dst := nodes[0], nodes[2]
	for i := range 4 {
		parent, state, err := src.store.Snapshot()
		check(t, err)
		b, err := blockchain.Build(g, parent, state, parent.Timestamp+5, nil, keys[i%3])
		check(t, err)
		for _, k := range keys {
			check(t, b.Approve(k))
		}
		check(t, src.commit(b))
	}
	check(t, dst.syncFrom(context.Background(), local{"src": src}, "src"))
	if src.head().Hash != dst.head().Hash || dst.head().Height != 4 {
		t.Fatal("複数ブロックを追従できませんでした")
	}
}

func TestRejectInvalidRequests(t *testing.T) {
	_, _, nodes := setup(t)
	future, err := nodes[0].engine.Propose(time.Now().Unix()+60, nil)
	check(t, err)
	proposal, err := encode(message{Kind: "propose", Block: &future})
	check(t, err)
	for _, bad := range [][]byte{
		proposal, nil, []byte(`{"kind":"unknown"}`), []byte(`{"kind":"get","height":1,"height":2}`),
		bytes.Repeat([]byte("x"), maxMessage+1),
		bytes.Repeat([]byte("{}"), block.MaxTransactions+6),
	} {
		if _, err := nodes[1].Handle("test", bad); err == nil {
			t.Fatal("不正な要求を拒否できませんでした")
		}
	}
	_, _, pending, err := nodes[1].store.SigningSnapshot()
	check(t, err)
	if pending != nil {
		t.Fatal("未来の提案に署名しました")
	}
}

func TestRunAndCancel(t *testing.T) {
	g, keys, nodes := setup(t)
	tx, err := transaction.New(keys[0], g.ChainID, g.AdminAddress, 1, transaction.MinFee, 0)
	check(t, err)
	check(t, nodes[1].Submit(tx))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- nodes[1].Run(ctx, local{"a": nodes[0], "c": nil}) }()
	for len(nodes[0].Pending()) == 0 && ctx.Err() == nil {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-result:
		check(t, err)
	case <-time.After(time.Second):
		t.Fatal("ノードが停止しませんでした")
	}
	if len(nodes[0].Pending()) != 1 {
		t.Fatal("切断中のピアが別のピアへの配信を妨げました")
	}
}
