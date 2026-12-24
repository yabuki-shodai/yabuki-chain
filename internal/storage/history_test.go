package storage

import (
	"math"
	"path/filepath"
	"testing"

	bolt "go.etcd.io/bbolt"

	"github.com/yabuki-shodai/yabuki-chain/internal/block"
)

func TestHistoryAndMigration(t *testing.T) {
	g, b := fixture(t)
	path := filepath.Join(t.TempDir(), "history.db")
	s, err := Open(path, g)
	requireOK(t, err)
	before, err := s.Metrics()
	requireOK(t, err)
	if before.Height != 0 || before.TPS != 0 || before.BlockInterval != 0 || before.Hash != before.GenesisHash {
		t.Fatal("Genesis の集計が不正です")
	}
	requireOK(t, s.Append(b))
	verify := func() {
		t.Helper()
		tr := b.Transactions[0]
		for _, addr := range []string{"", tr.From, tr.To} {
			page, err := s.History(addr, 0, 1)
			requireOK(t, err)
			if page.More || len(page.Items) != 1 || page.Items[0] != (HistoryItem{tr, b.Height, b.Timestamp}) {
				t.Fatal("履歴が確定取引と異なります")
			}
			page, err = s.History(addr, math.MaxUint64, 1)
			requireOK(t, err)
			if len(page.Items) != 0 || page.More {
				t.Fatal("履歴の末尾を超えるページが空ではありません")
			}
		}
		m, err := s.Metrics()
		requireOK(t, err)
		if m.Height != 1 || m.Hash != b.Hash || m.TPS != 0.2 || m.BlockInterval != 5 {
			t.Fatalf("ブロック集計が不正です %+v", m)
		}
	}
	verify()
	requireOK(t, s.db.Update(func(tx *bolt.Tx) error {
		if err := tx.DeleteBucket([]byte(history)); err != nil {
			return err
		}
		return tx.DeleteBucket([]byte(summaries))
	}))
	requireOK(t, s.Close())
	s, err = Open(path, g)
	requireOK(t, err)
	defer s.Close()
	verify()
}

func TestMetricsWindow(t *testing.T) {
	g, b := fixture(t)
	s, err := Open(filepath.Join(t.TempDir(), "metrics.db"), g)
	requireOK(t, err)
	defer s.Close()
	requireOK(t, s.Append(b))
	requireOK(t, s.db.Update(func(tx *bolt.Tx) error {
		for i := uint64(2); i <= 61; i++ {
			if err := indexBlock(tx, block.Block{Height: i, Timestamp: 5 + int64(i-1)*3}); err != nil {
				return err
			}
		}
		return nil
	}))
	stats, err := s.Metrics()
	requireOK(t, err)
	if stats.TPS != 0 || stats.BlockInterval != 3 {
		t.Fatalf("直近60件の範囲外が含まれています %+v", stats)
	}
}
