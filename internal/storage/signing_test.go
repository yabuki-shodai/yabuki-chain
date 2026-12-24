package storage

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	bolt "go.etcd.io/bbolt"
)

func TestReserveBeforeSigning(t *testing.T) {
	g, b := fixture(t)
	path := filepath.Join(t.TempDir(), "signing.db")
	s, err := Open(path, g)
	requireOK(t, err)
	interrupted := errors.New("署名前に停止しました")
	err = s.WithCandidate(b, func() error {
		_, _, pending, err := s.SigningSnapshot()
		requireOK(t, err)
		if pending == nil || !sameCandidate(*pending, b) || pending.Signature != "" || len(pending.Approvals) != 0 {
			t.Fatal("署名前に候補本体が保存されていません")
		}
		return interrupted
	})
	if !errors.Is(err, interrupted) {
		t.Fatalf("署名エラーが返りませんでした %v", err)
	}
	requireOK(t, s.Close())
	s, err = Open(path, g)
	requireOK(t, err)
	defer s.Close()
	_, _, pending, err := s.SigningSnapshot()
	requireOK(t, err)
	if pending == nil || !sameCandidate(*pending, b) {
		t.Fatal("署名処理の中断で候補が失われました")
	}
	requireOK(t, s.Append(b))
	if err := s.WithCandidate(b, func() error {
		t.Fatal("古い高さで署名処理を開始しました")
		return nil
	}); err == nil {
		t.Fatal("古い高さの候補を受理しました")
	}
}

func TestCorruptCandidate(t *testing.T) {
	g, b := fixture(t)
	for _, mode := range []string{"欠落", "改変"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "signing.db")
			s, err := Open(path, g)
			requireOK(t, err)
			requireOK(t, s.WithCandidate(b, func() error { return nil }))
			requireOK(t, s.db.Update(func(tx *bolt.Tx) error {
				bucket := tx.Bucket([]byte(signing))
				if mode == "欠落" {
					return bucket.Delete([]byte("candidate"))
				}
				corrupt := b
				corrupt.Signature, corrupt.Approvals = "", nil
				corrupt.Timestamp++
				data, err := json.Marshal(corrupt)
				if err != nil {
					return err
				}
				return bucket.Put([]byte("candidate"), data)
			}))
			requireOK(t, s.Close())
			if db, err := Open(path, g); err == nil {
				db.Close()
				t.Fatal("壊れた署名候補を受理しました")
			}
		})
	}
}
