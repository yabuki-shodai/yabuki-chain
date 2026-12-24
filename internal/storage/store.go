// Package storage は確定ブロックとその適用後の状態を bbolt に保存する。
package storage

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/yabuki-shodai/yabuki-chain/internal/account"
	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/blockchain"
	"github.com/yabuki-shodai/yabuki-chain/internal/config"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

var ErrNotFound = errors.New("対象のデータがありません")

const (
	blocks       = "blocks"
	heights      = "heights"
	transactions = "transactions"
	accounts     = "accounts"
)

type Store struct {
	db     *bolt.DB
	g      config.Genesis
	signMu sync.Mutex
}

// Open は空の DB に限り Genesis を作成し、既存の DB は起点と先端を検査する。
func Open(path string, g config.Genesis) (*Store, error) {
	g.Validators = slices.Clone(g.Validators)
	first, initial, err := blockchain.Genesis(g)
	if err != nil {
		return nil, err
	}
	db, err := bolt.Open(path, 0600, &bolt.Options{Timeout: time.Second})
	if err != nil {
		return nil, err
	}
	err = db.Update(func(tx *bolt.Tx) error {
		key, _ := tx.Cursor().First()
		empty := key == nil
		for _, name := range []string{blocks, heights, transactions, accounts} {
			if empty {
				if _, err := tx.CreateBucket([]byte(name)); err != nil {
					return err
				}
			} else if tx.Bucket([]byte(name)) == nil {
				return fmt.Errorf("DB の %s が欠落しています", name)
			}
		}
		if empty {
			if err := initHistory(tx); err != nil {
				return err
			}
			return save(tx, first, nil, initial)
		}
		if err := checkChain(tx, g); err != nil {
			return err
		}
		return initHistory(tx)
	})
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Store{db: db, g: g}, nil
}

func (s *Store) Close() error {
	s.signMu.Lock()
	defer s.signMu.Unlock()
	return s.db.Close()
}

func checkChain(tx *bolt.Tx, g config.Genesis) error {
	first, err := readBlock(tx, heightKey(0))
	if err != nil {
		return err
	}
	if err := blockchain.ValidateGenesis(g, first); err != nil {
		return err
	}
	tip, state, err := snapshot(tx)
	if err != nil {
		return err
	}
	if state.Root() != tip.StateRoot {
		return errors.New("保存状態と先端ブロックの状態ルートが一致しません")
	}
	candidate, err := pending(tx, tip)
	if err != nil {
		return err
	}
	if candidate != nil {
		draft, err := blockchain.Draft(g, tip, state, candidate.Timestamp, candidate.Transactions, candidate.Validator)
		if err != nil {
			return err
		}
		if !sameCandidate(draft, *candidate) {
			return errors.New("保存した署名候補が再実行結果と一致しません")
		}
	}
	if tip.Height == 0 {
		return nil
	}
	parent, err := readBlock(tx, heightKey(tip.Height-1))
	if err != nil {
		return err
	}
	if err := blockchain.ValidateHeader(g, parent, tip); err != nil {
		return err
	}
	for _, tr := range tip.Transactions {
		stored, err := readTransaction(tx, g.ChainID, tr.Hash)
		if err != nil {
			return err
		}
		if stored != tr {
			return errors.New("先端ブロックと保存済みの取引が一致しません")
		}
	}
	return nil
}

// Append は先端の読み取りから新しい状態の反映までを同じ書き込みトランザクションで行う。
func (s *Store) Append(b block.Block) error {
	s.signMu.Lock()
	defer s.signMu.Unlock()
	return s.db.Update(func(tx *bolt.Tx) error {
		parent, current, err := snapshot(tx)
		if err != nil {
			return err
		}
		next, err := blockchain.Apply(s.g, parent, current, b)
		if err != nil {
			return err
		}
		if err := finishCandidate(tx, parent, b); err != nil {
			return err
		}
		return save(tx, b, current, next)
	})
}

func heightKey(height uint64) []byte {
	return binary.BigEndian.AppendUint64(nil, height)
}

func save(tx *bolt.Tx, b block.Block, current, next account.State) error {
	key := heightKey(b.Height)
	index := tx.Bucket([]byte(heights))
	if index.Get([]byte(b.Hash)) != nil {
		return errors.New("ブロックハッシュが重複しています")
	}
	if err := write(tx, blocks, key, b); err != nil {
		return err
	}
	if err := index.Put([]byte(b.Hash), key); err != nil {
		return err
	}
	for _, tr := range b.Transactions {
		if err := write(tx, transactions, []byte(tr.Hash), tr); err != nil {
			return err
		}
	}
	for addr, a := range next {
		if old, ok := current[addr]; ok && a == old {
			continue
		}
		if err := write(tx, accounts, []byte(addr), a); err != nil {
			return err
		}
	}
	return indexBlock(tx, b)
}

func write(tx *bolt.Tx, name string, key []byte, value any) error {
	bucket := tx.Bucket([]byte(name))
	if name != accounts && bucket.Get(key) != nil {
		return fmt.Errorf("%s の履歴が重複しています", name)
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return bucket.Put(key, data)
}

func read(tx *bolt.Tx, name string, key []byte, dest any) error {
	data := tx.Bucket([]byte(name)).Get(key)
	if data == nil {
		return ErrNotFound
	}
	return json.Unmarshal(data, dest)
}

func readBlock(tx *bolt.Tx, key []byte) (block.Block, error) {
	var b block.Block
	if err := read(tx, blocks, key, &b); err != nil {
		return block.Block{}, err
	}
	if !bytes.Equal(heightKey(b.Height), key) || !bytes.Equal(tx.Bucket([]byte(heights)).Get([]byte(b.Hash)), key) {
		return block.Block{}, errors.New("ブロックの高さと索引が一致しません")
	}
	return b, nil
}

func snapshot(tx *bolt.Tx) (block.Block, account.State, error) {
	// 固定長ビッグエンディアンのため、末尾のキーが最大の高さになる。
	key, _ := tx.Bucket([]byte(blocks)).Cursor().Last()
	tip, err := readBlock(tx, key)
	if err != nil {
		return block.Block{}, nil, err
	}
	state := make(account.State)
	err = tx.Bucket([]byte(accounts)).ForEach(func(k, v []byte) error {
		var a account.Account
		if err := json.Unmarshal(v, &a); err != nil {
			return err
		}
		state[string(k)] = a
		return nil
	})
	return tip, state, err
}

// Snapshot は同じ時点の先端と口座の独立したコピーを返す。
func (s *Store) Snapshot() (tip block.Block, state account.State, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		tip, state, err = snapshot(tx)
		return err
	})
	return
}

func (s *Store) BlockByHeight(height uint64) (b block.Block, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		b, err = readBlock(tx, heightKey(height))
		return err
	})
	return
}

func (s *Store) BlockByHash(hash string) (b block.Block, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		key := tx.Bucket([]byte(heights)).Get([]byte(hash))
		if key == nil {
			return ErrNotFound
		}
		b, err = readBlock(tx, key)
		if err == nil && b.Hash != hash {
			return errors.New("ブロックハッシュと索引が一致しません")
		}
		return err
	})
	return
}

func readTransaction(tx *bolt.Tx, chainID, hash string) (transaction.Transaction, error) {
	var tr transaction.Transaction
	if err := read(tx, transactions, []byte(hash), &tr); err != nil {
		return transaction.Transaction{}, err
	}
	if tr.Hash != hash {
		return transaction.Transaction{}, errors.New("取引 ID と検索キーが一致しません")
	}
	if err := tr.Validate(chainID); err != nil {
		return transaction.Transaction{}, err
	}
	return tr, nil
}

func (s *Store) Transaction(hash string) (tr transaction.Transaction, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		tr, err = readTransaction(tx, s.g.ChainID, hash)
		return err
	})
	return
}

func (s *Store) Account(address string) (a account.Account, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		return read(tx, accounts, []byte(address), &a)
	})
	return
}
