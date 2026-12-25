// ノードの初期化、起動、ウォレット操作を行う。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/localnet"
	"github.com/yabuki-shodai/yabuki-chain/internal/network"
	"github.com/yabuki-shodai/yabuki-chain/internal/node"
	"github.com/yabuki-shodai/yabuki-chain/internal/rpc"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root := os.Getenv("YABUKI_DATA_DIR")
	if root == "" {
		root = "/data"
	}
	if err := run(ctx, root, os.Args[1:]); err != nil {
		slog.Error("コマンドに失敗しました", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, root string, args []string) error {
	if len(args) == 1 && args[0] == "init" {
		if err := localnet.Init(root); err != nil {
			return err
		}
		slog.Info("ローカルネットの初期化と検証が完了しました")
		return nil
	}
	if len(args) == 2 && args[0] == "node" {
		if index, err := strconv.Atoi(args[1]); err == nil && index >= 1 && index <= 3 {
			return start(ctx, root, index)
		}
	}
	return walletCommand(os.Stdout, args)
}

func seeds(peers []string, index int) ([]string, error) {
	bases := []string{"/dns4/node1/tcp/4001", "/dns4/node2/tcp/4001", "/dns4/node3/tcp/4001"}
	if raw := os.Getenv("YABUKI_PEER_ADDRS"); raw != "" {
		bases = strings.Split(raw, ",")
	}
	if len(bases) != 3 || len(peers) != 3 || index < 1 || index > 3 {
		return nil, errors.New("接続先は登録順に3件指定してください")
	}
	seen := map[string]bool{}
	var addrs []string
	for i, pub := range peers {
		if !network.ValidPeerAddress(bases[i]) || seen[bases[i]] {
			return nil, errors.New("接続先が不正または重複しています")
		}
		seen[bases[i]] = true
		if i+1 == index {
			continue
		}
		id, err := network.PublicID(pub)
		if err != nil {
			return nil, err
		}
		addrs = append(addrs, bases[i]+"/p2p/"+id)
	}
	return addrs, nil
}

func start(ctx context.Context, root string, index int) (err error) {
	rpcListen := os.Getenv("YABUKI_RPC_LISTEN")
	if rpcListen != "" {
		addr, err := netip.ParseAddrPort(rpcListen)
		if index != 1 || err != nil || addr.Port() == 0 || !(addr.Addr().IsLoopback() || addr.Addr().IsUnspecified()) {
			return errors.New("RPC は node1 のループバックまたはコンテナ用待受先とポートを指定してください")
		}
	}
	public := filepath.Join(root, "public")
	dir := filepath.Join(root, fmt.Sprintf("node%d", index))
	c, err := localnet.Load(public, dir, index)
	if err != nil {
		return err
	}
	peers, err := seeds(c.Peers, index)
	if err != nil {
		return err
	}
	store, err := storage.Open(filepath.Join(dir, "chain.db"), c.Genesis)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	first, err := store.BlockByHeight(0)
	if err != nil {
		return err
	}
	n, err := node.New(c.Genesis, store, c.Validator, 5*time.Second)
	if err != nil {
		return err
	}
	if index == 3 && os.Getenv("YABUKI_DEMO") == "1" {
		if err := submitDemo(public, store, n); err != nil {
			return err
		}
	}
	listen := os.Getenv("YABUKI_P2P_LISTEN")
	if listen == "" {
		listen = "/ip4/0.0.0.0/tcp/4001"
	}
	transport, err := network.New(ctx, c.Identity, listen, peers, first.Hash, n.Handle)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, transport.Close()) }()
	tip, _, err := store.Snapshot()
	if err != nil {
		return err
	}
	slog.Info("ノード起動", "node", index, "genesis", first.Hash, "height", tip.Height, "hash", tip.Hash)
	if rpcListen == "" {
		return n.Run(ctx, transport)
	}
	listener, err := net.Listen("tcp", rpcListen)
	if err != nil {
		return err
	}
	return serve(ctx, listener, rpc.New(c.Genesis, store, n, transport), func(ctx context.Context) error {
		return n.Run(ctx, transport)
	})
}

// serve は RPC とノードのどちらかが終了した時点でもう一方も停止する。
func serve(ctx context.Context, listener net.Listener, handler http.Handler, runNode func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	mux := http.NewServeMux()
	mux.Handle("/rpc", handler)
	server := &http.Server{
		Handler: mux, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	done := make(chan error, 1)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		done <- err
		cancel()
	}()
	slog.Info("RPC を開始しました", "address", listener.Addr())
	runErr := runNode(ctx)
	shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	err := server.Shutdown(shutdown)
	if err != nil {
		err = errors.Join(err, server.Close())
	}
	return errors.Join(runErr, err, <-done)
}

func submitDemo(public string, store *storage.Store, n *node.Node) error {
	data, err := os.ReadFile(filepath.Join(public, "demo.json"))
	if err != nil {
		return err
	}
	var tx transaction.Transaction
	if err := json.Unmarshal(data, &tx); err != nil {
		return err
	}
	if _, err := store.Transaction(tx.Hash); err == nil {
		slog.Info("デモ送金は確定済みです", "hash", tx.Hash)
		return nil
	} else if !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if err := n.Submit(tx); err != nil {
		return err
	}
	slog.Info("デモ送金を受理しました", "hash", tx.Hash)
	return nil
}
