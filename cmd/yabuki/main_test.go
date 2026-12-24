package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/blockchain"
	"github.com/yabuki-shodai/yabuki-chain/internal/localnet"
	"github.com/yabuki-shodai/yabuki-chain/internal/node"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestCommands(t *testing.T) {
	t.Setenv("YABUKI_PEER_ADDRS", "")
	ctx := context.Background()
	root := t.TempDir()
	for _, args := range [][]string{nil, {"init", "extra"}, {"node"}, {"node", "0"}, {"node", "4"}, {"node", "bad"}} {
		if err := run(ctx, root, args); err == nil {
			t.Fatalf("不正な引数を受理しました %v", args)
		}
	}
	check(t, run(ctx, root, []string{"init"}))
	check(t, run(ctx, root, []string{"init"}))
	cfg, err := localnet.Load(filepath.Join(root, "public"), filepath.Join(root, "node2"), 2)
	check(t, err)
	addrs, err := seeds(cfg.Peers, 2)
	check(t, err)
	if len(addrs) != 2 || !strings.HasPrefix(addrs[0], "/dns4/node1/tcp/4001/p2p/") ||
		!strings.HasPrefix(addrs[1], "/dns4/node3/tcp/4001/p2p/") {
		t.Fatal("自分以外の2台を接続先に指定できませんでした")
	}
}

func TestDemoOnlyOnce(t *testing.T) {
	root := t.TempDir()
	check(t, run(context.Background(), root, []string{"init"}))
	public := filepath.Join(root, "public")
	dir := filepath.Join(root, "node3")
	cfg, err := localnet.Load(public, dir, 3)
	check(t, err)
	s, err := storage.Open(filepath.Join(dir, "chain.db"), cfg.Genesis)
	check(t, err)
	defer s.Close()
	n, err := node.New(cfg.Genesis, s, cfg.Validator, 5*time.Second)
	check(t, err)
	check(t, submitDemo(public, s, n))
	if len(n.Pending()) != 1 {
		t.Fatal("未確定のデモ送金がありません")
	}
	parent, state, err := s.Snapshot()
	check(t, err)
	var nodes []localnet.Config
	for i := 1; i <= 3; i++ {
		c, err := localnet.Load(public, filepath.Join(root, fmt.Sprintf("node%d", i)), i)
		check(t, err)
		nodes = append(nodes, c)
	}
	b, err := blockchain.Build(cfg.Genesis, parent, state, parent.Timestamp+5, n.Pending(), nodes[0].Validator)
	check(t, err)
	for _, c := range nodes {
		check(t, b.Approve(c.Validator))
	}
	check(t, s.Append(b))
	restarted, err := node.New(cfg.Genesis, s, cfg.Validator, 5*time.Second)
	check(t, err)
	check(t, submitDemo(public, s, restarted))
	if len(restarted.Pending()) != 0 {
		t.Fatal("確定済みのデモ送金が再実行されました")
	}
}
