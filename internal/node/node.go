// Package node は取引の配信、確定ブロックの同期、PoA の進行を管理する。
package node

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/account"
	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/config"
	"github.com/yabuki-shodai/yabuki-chain/internal/consensus/poa"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/mempool"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

type Transport interface {
	Peers() []string
	Call(ctx context.Context, peer string, data []byte) ([]byte, error)
}

type Node struct {
	store      *storage.Store
	engine     *poa.Engine
	validators []string
	public     string
	interval   time.Duration
	running    sync.Mutex

	// ローカル状態の更新中は他の送金を受理しない。通信はロック外で行う。
	mu    sync.Mutex
	tip   block.Block
	state account.State
	pool  *mempool.Pool
}

func New(g config.Genesis, store *storage.Store, key ed25519.PrivateKey, interval time.Duration) (*Node, error) {
	if interval < time.Second || interval%time.Second != 0 {
		return nil, errors.New("生成間隔は1秒以上の整数秒を指定してください")
	}
	engine, err := poa.New(g, store, key)
	if err != nil {
		return nil, err
	}
	pub, err := crypto.PublicKey(key)
	if err != nil {
		return nil, err
	}
	tip, state, err := store.Snapshot()
	if err != nil {
		return nil, err
	}
	return &Node{
		store: store, engine: engine, validators: slices.Clone(g.Validators), public: pub,
		interval: interval, tip: tip, state: state, pool: mempool.New(g),
	}, nil
}

func (n *Node) Submit(tx transaction.Transaction) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.pool.Add(tx, n.state)
}

func (n *Node) Pending() []transaction.Transaction {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.pool.Pending()
}

func (n *Node) head() block.Block {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.tip
}

func (n *Node) commit(b block.Block) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	// もう一方のピアから先に取得できた分は再適用しない。
	if b.Height <= n.tip.Height {
		return nil
	}
	if b.Timestamp > time.Now().Unix()+2 {
		return errors.New("確定ブロックの時刻が未来です")
	}
	if err := n.engine.Commit(b); err != nil {
		return err
	}
	tip, state, err := n.store.Snapshot()
	if err != nil {
		return err
	}
	n.tip, n.state = tip, state
	n.pool.Recheck(state)
	slog.Info("ブロック確定", "height", b.Height, "hash", b.Hash, "transactions", len(b.Transactions))
	return nil
}

// Run は通信失敗時も他のピアとの交換を継続し、次の周期に再試行する。
func (n *Node) Run(ctx context.Context, t Transport) error {
	if t == nil || !n.running.TryLock() {
		return errors.New("通信手段がないか、既に起動しています")
	}
	defer n.running.Unlock()
	ticker := time.NewTicker(min(time.Second, n.interval/4))
	defer ticker.Stop()
	for ctx.Err() == nil {
		peers := t.Peers()
		eachPeer(ctx, peers, func(peer string) error {
			if err := n.syncFrom(ctx, t, peer); err != nil {
				return err
			}
			if txs := n.Pending(); len(txs) != 0 {
				_, err := call(ctx, t, peer, message{Kind: "txs", Transactions: txs}, "ack")
				return err
			}
			return nil
		})
		if ctx.Err() == nil {
			if err := n.propose(ctx, t, peers); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
	return nil
}

func eachPeer(ctx context.Context, peers []string, work func(string) error) {
	var wg sync.WaitGroup
	for _, peer := range peers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := work(peer); err != nil && ctx.Err() == nil {
				slog.Warn("ピアとの交換に失敗しました", "peer", peer, "error", err)
			}
		}()
	}
	wg.Wait()
}

func (n *Node) syncFrom(ctx context.Context, t Transport, peer string) error {
	for i := 0; i < 16 && ctx.Err() == nil; i++ {
		height := n.head().Height + 1
		reply, err := call(ctx, t, peer, message{Kind: "get", Height: height}, "block")
		if err != nil || reply.Block == nil {
			return err
		}
		if reply.Block.Height != height {
			return errors.New("要求した高さと異なるブロックです")
		}
		if err := n.commit(*reply.Block); err != nil {
			return err
		}
	}
	return nil
}

func (n *Node) propose(ctx context.Context, t Transport, peers []string) error {
	parent := n.head()
	now := time.Now().Unix()
	if n.validators[parent.Height%uint64(len(n.validators))] != n.public || now-parent.Timestamp < int64(n.interval/time.Second) {
		return nil
	}
	b, err := n.engine.Propose(now, n.Pending())
	if err != nil {
		return err
	}
	votes := make(chan block.Approval, len(peers))
	eachPeer(ctx, peers, func(peer string) error {
		reply, err := call(ctx, t, peer, message{Kind: "propose", Block: &b}, "vote")
		if err != nil {
			return err
		}
		a := *reply.Approval
		if a.Validator == n.public || !slices.Contains(n.validators, a.Validator) ||
			!crypto.Verify(a.Validator, crypto.Hash("approval", b.Hash), a.Signature) {
			return errors.New("承認者または署名が不正です")
		}
		votes <- a
		return nil
	})
	close(votes)
	seen := make(map[string]bool)
	for vote := range votes {
		if !seen[vote.Validator] {
			b.Approvals = append(b.Approvals, vote)
			seen[vote.Validator] = true
		}
	}
	if len(b.Approvals) < len(n.validators) || ctx.Err() != nil {
		return nil
	}
	return n.commit(b)
}
