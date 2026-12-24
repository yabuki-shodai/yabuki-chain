package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/localnet"
	"github.com/yabuki-shodai/yabuki-chain/internal/node"
	"github.com/yabuki-shodai/yabuki-chain/internal/rpc"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
)

type noPeers struct{}

func (noPeers) Peers() []string { return nil }

func TestCLIOverHTTP(t *testing.T) {
	root := t.TempDir()
	check(t, localnet.Init(root))
	cfg, err := localnet.Load(filepath.Join(root, "public"), filepath.Join(root, "node1"), 1)
	check(t, err)
	s, err := storage.Open(filepath.Join(root, "node1", "chain.db"), cfg.Genesis)
	check(t, err)
	defer s.Close()
	n, err := node.New(cfg.Genesis, s, cfg.Validator, 5*time.Second)
	check(t, err)
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	check(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, l, rpc.New(cfg.Genesis, s, n, noPeers{}), func(ctx context.Context) error {
			<-ctx.Done()
			return nil
		})
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			check(t, err)
		case <-time.After(6 * time.Second):
			t.Error("RPC の終了に失敗しました")
		}
	}()
	url := "http://" + l.Addr().String()
	response, err := http.Get(url + "/")
	check(t, err)
	check(t, response.Body.Close())
	if response.StatusCode != 404 {
		t.Fatal("RPC 以外のパスを受け付けました")
	}
	url += "/rpc"
	call := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		check(t, walletCommand(&out, args))
		return strings.TrimSpace(out.String())
	}
	key := filepath.Join(root, "wallet.key")
	addr := call("wallet", "create", key)
	if !crypto.ValidAddress(addr) || call("wallet", "address", key) != addr || call("balance", url, addr) != "0" {
		t.Fatal("アドレスまたは初期残高が不正です")
	}
	var b block.Block
	check(t, json.Unmarshal([]byte(call("block", url, "0")), &b))
	if b.Height != 0 || !crypto.ValidHash(b.Hash) {
		t.Fatal("取得した Genesis が不正です")
	}
	hash := call("send", url, cfg.Genesis.ChainID, filepath.Join(root, "admin", "admin.key"), addr, "1.25")
	got := n.Pending()
	if len(got) != 1 || got[0].Hash != hash || got[0].To != addr || got[0].Amount != 125_000_000 {
		t.Fatal("送金結果が不正です")
	}
}

func TestConfiguration(t *testing.T) {
	root := t.TempDir()
	check(t, localnet.Init(root))
	cfg, err := localnet.Load(filepath.Join(root, "public"), filepath.Join(root, "node1"), 1)
	check(t, err)
	t.Setenv("YABUKI_PEER_ADDRS", "/ip6/::1/tcp/1,/ip6/::1/tcp/2,/ip6/::1/tcp/3")
	got, err := seeds(cfg.Peers, 1)
	check(t, err)
	if len(got) != 2 || !strings.HasPrefix(got[0], "/ip6/::1/tcp/2/p2p/") {
		t.Fatal("接続先の順序が不正です")
	}
	for _, v := range []string{"bad", "/ip6/::1/tcp/1,/ip6/::1/tcp/1,/ip6/::1/tcp/2", "bad,/ip6/::1/tcp/2,/ip6/::1/tcp/3"} {
		t.Setenv("YABUKI_PEER_ADDRS", v)
		if _, err := seeds(cfg.Peers, 1); err == nil {
			t.Fatal("不正な接続先を受理しました")
		}
	}
	t.Setenv("YABUKI_PEER_ADDRS", "")
	t.Setenv("YABUKI_RPC_LISTEN", "127.0.0.1:8545")
	if start(context.Background(), root, 2) == nil {
		t.Fatal("node2 で RPC を開始しました")
	}
	t.Setenv("YABUKI_RPC_LISTEN", "bad")
	if start(context.Background(), root, 1) == nil {
		t.Fatal("不正な RPC 待受先を受理しました")
	}
	for _, args := range [][]string{
		{"balance", "http://user:pass@host/rpc", "abc"},
		{"block", "http://localhost/rpc", "-1"},
		{"send", "http://localhost/rpc", "chain", "key", "to", "1e8"},
	} {
		var out bytes.Buffer
		if err := walletCommand(&out, args); err == nil || out.Len() != 0 {
			t.Fatal("不正な CLI 入力を拒否できませんでした")
		}
	}
}
