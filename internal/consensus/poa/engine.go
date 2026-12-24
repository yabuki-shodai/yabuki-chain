// Package poa は登録バリデータによる提案、承認と確定を扱う。
package poa

import (
	"crypto/ed25519"
	"errors"
	"slices"

	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/blockchain"
	"github.com/yabuki-shodai/yabuki-chain/internal/config"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

type Engine struct {
	g      config.Genesis
	store  *storage.Store
	key    ed25519.PrivateKey
	public string
}

func New(g config.Genesis, store *storage.Store, key ed25519.PrivateKey) (*Engine, error) {
	if store == nil {
		return nil, errors.New("署名候補の保存先が必要です")
	}
	genesis, err := store.BlockByHeight(0)
	if err != nil {
		return nil, err
	}
	if err := blockchain.ValidateGenesis(g, genesis); err != nil {
		return nil, err
	}
	public, err := crypto.PublicKey(key)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(g.Validators, public) {
		return nil, errors.New("未登録のバリデータです")
	}
	g.Validators = slices.Clone(g.Validators)
	return &Engine{g: g, store: store, key: slices.Clone(key), public: public}, nil
}

// Propose は永続化済みの候補があれば、以前の時刻と取引を使って再検証、再署名する。
func (e *Engine) Propose(timestamp int64, txs []transaction.Transaction) (block.Block, error) {
	parent, state, pending, err := e.store.SigningSnapshot()
	if err != nil {
		return block.Block{}, err
	}
	if pending != nil {
		timestamp, txs = pending.Timestamp, pending.Transactions
	}
	b, err := blockchain.Draft(e.g, parent, state, timestamp, txs, e.public)
	if err != nil {
		return block.Block{}, err
	}
	err = e.store.WithCandidate(b, func() error {
		sig, err := crypto.Sign(e.key, b.Hash)
		if err != nil {
			return err
		}
		b.Signature = sig
		return b.Approve(e.key)
	})
	if err != nil {
		return block.Block{}, err
	}
	return b, nil
}

// Vote は取引と状態を再検証後、同一候補への承認だけを繰り返し返せる。
func (e *Engine) Vote(b block.Block) (block.Approval, error) {
	parent, state, err := e.store.Snapshot()
	if err != nil {
		return block.Approval{}, err
	}
	if _, err := blockchain.ValidateProposal(e.g, parent, state, b); err != nil {
		return block.Approval{}, err
	}
	// 既存の承認は検証済み。呼び出し元のスライスに追記しない。
	b.Approvals = nil
	if err := e.store.WithCandidate(b, func() error { return b.Approve(e.key) }); err != nil {
		return block.Approval{}, err
	}
	return b.Approvals[0], nil
}

// Commit は同期で受け取った確定ブロックも含め、全員の署名と状態を検証して保存する。
func (e *Engine) Commit(b block.Block) error {
	return e.store.Append(b)
}
