// Package block は通常ブロックの生成、検証、承認を行う。
package block

import (
	"crypto/ed25519"
	"errors"
	"math"
	"slices"

	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

const MaxTransactions = 1024
const maxApprovals = 3

type Block struct {
	Version          uint64                    `json:"version"`
	Height           uint64                    `json:"height"`
	Timestamp        int64                     `json:"timestamp"`
	PreviousHash     string                    `json:"previous_hash"`
	TransactionsRoot string                    `json:"transactions_root"`
	StateRoot        string                    `json:"state_root"`
	Validator        string                    `json:"validator"`
	Transactions     []transaction.Transaction `json:"transactions"`
	Signature        string                    `json:"signature"`
	Approvals        []Approval                `json:"approvals"`
	Hash             string                    `json:"hash"`
}

type Approval struct {
	Validator string `json:"validator"`
	Signature string `json:"signature"`
}

// TransactionsRoot は取引順を保ち、各段の奇数番目の余りを複製する。
func TransactionsRoot(txs []transaction.Transaction) string {
	if len(txs) == 0 {
		return crypto.Hash("empty")
	}
	level := make([]string, len(txs))
	for i, tx := range txs {
		level[i] = crypto.Hash("leaf", tx.Hash)
	}
	for len(level) > 1 {
		for i := 0; i < len(level); i += 2 {
			right := min(i+1, len(level)-1)
			level[i/2] = crypto.Hash("node", level[i], level[right])
		}
		level = level[:(len(level)+1)/2]
	}
	return level[0]
}

func (b Block) digest() string {
	return crypto.Hash("block", crypto.Uint(b.Version), crypto.Uint(b.Height), crypto.Uint(uint64(b.Timestamp)),
		b.PreviousHash, b.TransactionsRoot, b.StateRoot, b.Validator)
}

func New(parent Block, timestamp int64, stateRoot string, txs []transaction.Transaction, private ed25519.PrivateKey) (Block, error) {
	key, err := crypto.PublicKey(private)
	if err != nil {
		return Block{}, err
	}
	b, err := Unsigned(parent, timestamp, stateRoot, txs, key)
	if err != nil {
		return Block{}, err
	}
	b.Signature, err = crypto.Sign(private, b.Hash)
	if err != nil {
		return Block{}, err
	}
	return b, nil
}

// Unsigned は署名対象を確定し、秘密鍵を使わずに候補を組み立てる。
func Unsigned(parent Block, timestamp int64, stateRoot string, txs []transaction.Transaction, key string) (Block, error) {
	b := Block{
		Version: 1, Height: parent.Height + 1, Timestamp: timestamp, PreviousHash: parent.Hash,
		StateRoot: stateRoot, Validator: key, Transactions: txs,
	}
	if err := b.checkParent(parent); err != nil {
		return Block{}, err
	}
	if err := b.checkFields(); err != nil {
		return Block{}, err
	}
	b.Transactions = slices.Clone(txs)
	b.TransactionsRoot = TransactionsRoot(b.Transactions)
	b.Hash = b.digest()
	return b, nil
}

func (b Block) checkParent(parent Block) error {
	if parent.Height == math.MaxUint64 || b.Height != parent.Height+1 || b.PreviousHash != parent.Hash {
		return errors.New("親ブロックの高さまたはハッシュと整合しません")
	}
	if parent.Timestamp < 0 || b.Timestamp <= parent.Timestamp {
		return errors.New("ブロック時刻が不正です")
	}
	return nil
}

func (b Block) checkFields() error {
	if !crypto.ValidPublicKey(b.Validator) {
		return errors.New("提案者の公開鍵が不正です")
	}
	if b.Version != 1 || b.Height == 0 || b.Timestamp <= 0 {
		return errors.New("通常ブロックの版、高さまたは時刻が不正です")
	}
	if !crypto.ValidHash(b.PreviousHash) || !crypto.ValidHash(b.StateRoot) {
		return errors.New("親ハッシュまたは状態ルートの形式が不正です")
	}
	if len(b.Transactions) > MaxTransactions || len(b.Approvals) > maxApprovals {
		return errors.New("取引または承認の件数が上限を超えています")
	}
	for _, tx := range b.Transactions {
		if !crypto.ValidHash(tx.Hash) {
			return errors.New("取引 ID の形式が不正です")
		}
	}
	return nil
}

// Validate は親との整合性と署名を検証する。取引内容、登録鍵と確定に必要な承認数は上位層が検証する。
func (b Block) Validate(parent Block) error {
	if err := b.checkParent(parent); err != nil {
		return err
	}
	return b.checkProposal()
}

func (b Block) checkProposal() error {
	if err := b.checkFields(); err != nil {
		return err
	}
	if b.TransactionsRoot != TransactionsRoot(b.Transactions) || b.Hash != b.digest() {
		return errors.New("取引ルートまたはブロックハッシュが一致しません")
	}
	if !crypto.Verify(b.Validator, b.Hash, b.Signature) {
		return errors.New("提案者署名が不正です")
	}
	digest := crypto.Hash("approval", b.Hash)
	seen := make(map[string]bool)
	for _, a := range b.Approvals {
		if seen[a.Validator] || !crypto.Verify(a.Validator, digest, a.Signature) {
			return errors.New("承認者が重複しているか承認署名が不正です")
		}
		seen[a.Validator] = true
	}
	return nil
}

// Approve は親や状態との照合を済ませた提案に承認を追加する。
func (b *Block) Approve(private ed25519.PrivateKey) error {
	if err := b.checkProposal(); err != nil {
		return err
	}
	if len(b.Approvals) == maxApprovals {
		return errors.New("承認数が上限に達しています")
	}
	key, err := crypto.PublicKey(private)
	if err != nil {
		return err
	}
	for _, a := range b.Approvals {
		if a.Validator == key {
			return errors.New("同じ承認者による再承認はできません")
		}
	}
	sig, err := crypto.Sign(private, crypto.Hash("approval", b.Hash))
	if err != nil {
		return err
	}
	b.Approvals = append(b.Approvals, Approval{Validator: key, Signature: sig})
	return nil
}
