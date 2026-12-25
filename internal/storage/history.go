package storage

import (
	"bytes"
	"encoding/json"
	"errors"

	bolt "go.etcd.io/bbolt"

	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

const (
	history   = "history"
	summaries = "summaries"
)

type summary struct {
	Height    uint64
	Hash      string
	Timestamp int64
	Count     int
}

type reference struct {
	Height    uint64
	Timestamp int64
	Hash      string
}

// initHistory は既存 DB を初めて開いたときだけ、確定履歴から索引を構築する。
func initHistory(tx *bolt.Tx) error {
	h := tx.Bucket([]byte(history))
	s := tx.Bucket([]byte(summaries))
	if h != nil || s != nil {
		if h == nil || s == nil {
			return errors.New("取引索引またはブロック集計が欠落しています")
		}
		last, _ := tx.Bucket([]byte(blocks)).Cursor().Last()
		indexed, _ := s.Cursor().Last()
		if !bytes.Equal(last, indexed) {
			return errors.New("ブロック集計が先端と一致しません")
		}
		return nil
	}
	for _, name := range []string{history, summaries} {
		if _, err := tx.CreateBucket([]byte(name)); err != nil {
			return err
		}
	}
	return tx.Bucket([]byte(blocks)).ForEach(func(key, _ []byte) error {
		b, err := readBlock(tx, key)
		if err != nil {
			return err
		}
		return indexBlock(tx, b)
	})
}

func indexBlock(tx *bolt.Tx, b block.Block) error {
	if err := write(tx, summaries, heightKey(b.Height), summary{b.Height, b.Hash, b.Timestamp, len(b.Transactions)}); err != nil {
		return err
	}
	for _, tr := range b.Transactions {
		ref, err := json.Marshal(reference{b.Height, b.Timestamp, tr.Hash})
		if err != nil {
			return err
		}
		keys := []string{"all", tr.From}
		if tr.From != tr.To {
			keys = append(keys, tr.To)
		}
		for _, k := range keys {
			bucket, err := tx.Bucket([]byte(history)).CreateBucketIfNotExists([]byte(k))
			if err != nil {
				return err
			}
			seq, err := bucket.NextSequence()
			if err != nil {
				return err
			}
			if err := bucket.Put(heightKey(seq), ref); err != nil {
				return err
			}
		}
	}
	return nil
}

type HistoryItem struct {
	Transaction transaction.Transaction `json:"transaction"`
	Height      uint64                  `json:"height"`
	Timestamp   int64                   `json:"timestamp"`
}

type Page struct {
	Items []HistoryItem `json:"items"`
	More  bool          `json:"more"`
}

// History は最新の通番から直接ページの先頭を求め、指定件数だけ読み込む。
func (s *Store) History(address string, offset, limit uint64) (Page, error) {
	if limit == 0 || limit > 100 {
		return Page{}, errors.New("取得件数が範囲外です")
	}
	if address == "" {
		address = "all"
	}
	page := Page{Items: make([]HistoryItem, 0)}
	err := s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(history)).Bucket([]byte(address))
		if b == nil || b.Sequence() <= offset {
			return nil
		}
		first := b.Sequence() - offset
		page.More = first > limit
		for i := uint64(0); i < min(first, limit); i++ {
			var ref reference
			if err := json.Unmarshal(b.Get(heightKey(first-i)), &ref); err != nil {
				return err
			}
			tr, err := readTransaction(tx, s.g.ChainID, ref.Hash)
			if err != nil {
				return err
			}
			page.Items = append(page.Items, HistoryItem{tr, ref.Height, ref.Timestamp})
		}
		return nil
	})
	return page, err
}

type Metrics struct {
	GenesisHash   string  `json:"genesis_hash"`
	Height        uint64  `json:"height"`
	Hash          string  `json:"hash"`
	TPS           float64 `json:"tps"`
	BlockInterval float64 `json:"block_interval"`
}

// Metrics は単一の読み取り時点で直近60ブロックと直前の時刻を照合する。
func (s *Store) Metrics() (Metrics, error) {
	var result Metrics
	err := s.db.View(func(tx *bolt.Tx) error {
		var first, tip summary
		if err := read(tx, summaries, heightKey(0), &first); err != nil {
			return err
		}
		c := tx.Bucket([]byte(summaries)).Cursor()
		_, value := c.Last()
		if err := json.Unmarshal(value, &tip); err != nil {
			return err
		}
		result = Metrics{GenesisHash: first.Hash, Height: tip.Height, Hash: tip.Hash}
		current := tip
		var total int
		for i := uint64(0); i < min(60, tip.Height); i++ {
			total += current.Count
			_, value = c.Prev()
			var previous summary
			if err := json.Unmarshal(value, &previous); err != nil {
				return err
			}
			if previous.Height+1 != current.Height || previous.Timestamp >= current.Timestamp {
				return errors.New("ブロック集計の高さまたは時刻が不正です")
			}
			current = previous
		}
		if tip.Height > 0 {
			seconds := float64(tip.Timestamp - current.Timestamp)
			result.TPS = float64(total) / seconds
			result.BlockInterval = seconds / float64(tip.Height-current.Height)
		}
		return nil
	})
	return result, err
}
