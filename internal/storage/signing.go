package storage

import (
	"encoding/json"
	"errors"
	"slices"

	bolt "go.etcd.io/bbolt"

	"github.com/yabuki-shodai/yabuki-chain/internal/account"
	"github.com/yabuki-shodai/yabuki-chain/internal/block"
)

const signing = "signing"

// 候補の本体は提案者署名と承認の増減に依存しない。
func sameCandidate(a, b block.Block) bool {
	return a.Hash == b.Hash && a.Height == b.Height && a.Version == b.Version &&
		a.PreviousHash == b.PreviousHash && a.Timestamp == b.Timestamp &&
		a.TransactionsRoot == b.TransactionsRoot && a.StateRoot == b.StateRoot &&
		a.Validator == b.Validator && slices.Equal(a.Transactions, b.Transactions)
}

// blocks のシーケンスにも未確定の高さを記録し、候補の欠落時に再署名を防ぐ。
// 以前の DB ではシーケンスが0で signing バケットが存在しない。
func pending(tx *bolt.Tx, tip block.Block) (*block.Block, error) {
	height := tx.Bucket([]byte(blocks)).Sequence()
	bucket := tx.Bucket([]byte(signing))
	if bucket == nil && height == 0 {
		return nil, nil
	}
	if bucket == nil {
		return nil, errors.New("署名候補の保存領域がありません")
	}
	data := bucket.Get([]byte("candidate"))
	if height == 0 && data == nil {
		return nil, nil
	}
	var b block.Block
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, err
	}
	if height == 0 || height != tip.Height+1 || b.Height != height || b.PreviousHash != tip.Hash ||
		b.Signature != "" || len(b.Approvals) != 0 {
		return nil, errors.New("署名候補と先端ブロックが整合しません")
	}
	return &b, nil
}

// SigningSnapshot は先端と状態、再起動後も署名対象となる未確定候補を同時に取得する。
func (s *Store) SigningSnapshot() (tip block.Block, state account.State, candidate *block.Block, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		tip, state, err = snapshot(tx)
		if err != nil {
			return err
		}
		candidate, err = pending(tx, tip)
		return err
	})
	return
}

// WithCandidate は検証済み候補を先に永続化し、成功後に限り sign を実行する。
// DB 更新終了から署名までの間も Append を排他し、確定済みの高さに署名しない。
func (s *Store) WithCandidate(b block.Block, sign func() error) error {
	s.signMu.Lock()
	defer s.signMu.Unlock()
	err := s.db.Update(func(tx *bolt.Tx) error {
		key, _ := tx.Bucket([]byte(blocks)).Cursor().Last()
		tip, err := readBlock(tx, key)
		if err != nil {
			return err
		}
		if b.Height == 0 || b.Height != tip.Height+1 || b.PreviousHash != tip.Hash {
			return errors.New("先端に続かない候補には署名できません")
		}
		previous, err := pending(tx, tip)
		if err != nil {
			return err
		}
		if previous != nil {
			if !sameCandidate(*previous, b) {
				return errors.New("同じ高さの別の候補には署名できません")
			}
			return nil
		}
		if _, err := tx.CreateBucketIfNotExists([]byte(signing)); err != nil {
			return err
		}
		if err := tx.Bucket([]byte(blocks)).SetSequence(b.Height); err != nil {
			return err
		}
		b.Signature, b.Approvals = "", nil
		return write(tx, signing, []byte("candidate"), b)
	})
	if err != nil {
		return err
	}
	return sign()
}

func finishCandidate(tx *bolt.Tx, parent, b block.Block) error {
	previous, err := pending(tx, parent)
	if err != nil || previous == nil {
		return err
	}
	if !sameCandidate(*previous, b) {
		return errors.New("確定ブロックが署名候補と一致しません")
	}
	if err := tx.Bucket([]byte(blocks)).SetSequence(0); err != nil {
		return err
	}
	return tx.Bucket([]byte(signing)).Delete([]byte("candidate"))
}
