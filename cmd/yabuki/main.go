// ローカル3ノード用の初期化と起動を行う。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/localnet"
	"github.com/yabuki-shodai/yabuki-chain/internal/network"
	"github.com/yabuki-shodai/yabuki-chain/internal/node"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, "/data", os.Args[1:]); err != nil {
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
	return errors.New("使い方: yabuki init または yabuki node <1|2|3>")
}

func seeds(peers []string, index int) ([]string, error) {
	var addrs []string
	for i, pub := range peers {
		if i+1 == index {
			continue
		}
		id, err := network.PublicID(pub)
		if err != nil {
			return nil, err
		}
		addrs = append(addrs, fmt.Sprintf("/dns4/node%d/tcp/4001/p2p/%s", i+1, id))
	}
	return addrs, nil
}

func start(ctx context.Context, root string, index int) (err error) {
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
	transport, err := network.New(ctx, c.Identity, "/ip4/0.0.0.0/tcp/4001", peers, first.Hash, n.Handle)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, transport.Close()) }()
	tip, _, err := store.Snapshot()
	if err != nil {
		return err
	}
	slog.Info("ノード起動", "node", index, "genesis", first.Hash, "height", tip.Height, "hash", tip.Hash)
	return n.Run(ctx, transport)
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
