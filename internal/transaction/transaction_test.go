package transaction

import (
	"crypto/ed25519"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
)

func sample(t *testing.T) Transaction {
	t.Helper()
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	tx, err := New(key, "ybk-test", "ybk"+strings.Repeat("ab", 32), 100_000_000, MinFee, 7)
	if err != nil {
		t.Fatal(err)
	}
	return tx
}

func TestTransactionEncoding(t *testing.T) {
	tx := sample(t)
	// 別実装で算出した署名対象と、署名を含む取引 ID。
	if tx.signingHash() != "714a3006809d814301ecca65fda64eff70803216e4daa648cc5742e93295bead" ||
		tx.Hash != "dc109bdb5760e1d5d05c860a03e6378e13eb3ca52eb6e7b95dd5c6d981786c8c" {
		t.Fatal("ハッシュの固定値が一致しません")
	}
	data, err := json.Marshal(tx)
	if err != nil {
		t.Fatal(err)
	}
	var restored Transaction
	if err := json.Unmarshal(data, &restored); err != nil || restored != tx {
		t.Fatalf("JSON からの復元に失敗しました %v", err)
	}
	if err := restored.Validate("ybk-test"); err != nil {
		t.Fatal(err)
	}
	if restored.Validate("other-chain") == nil {
		t.Fatal("別チェーンの取引を受理しました")
	}
}

func TestTampering(t *testing.T) {
	original := sample(t)
	for name, change := range map[string]func(*Transaction){
		"version":    func(tx *Transaction) { tx.Version++ },
		"chain_id":   func(tx *Transaction) { tx.ChainID = "another-chain" },
		"from":       func(tx *Transaction) { tx.From = tx.To },
		"to":         func(tx *Transaction) { tx.To = tx.From },
		"public_key": func(tx *Transaction) { tx.PublicKey = "" },
		"amount":     func(tx *Transaction) { tx.Amount++ },
		"fee":        func(tx *Transaction) { tx.Fee++ },
		"nonce":      func(tx *Transaction) { tx.Nonce++ },
		"signature":  func(tx *Transaction) { tx.Signature = strings.Repeat("0", 128) },
		"hash":       func(tx *Transaction) { tx.Hash = strings.Repeat("1", 64) },
	} {
		tx := original
		change(&tx)
		if name != "hash" {
			tx.Hash = crypto.Hash("tx", tx.signingHash(), tx.Signature)
		}
		if tx.Validate(tx.ChainID) == nil {
			t.Errorf("%s の改変を見逃しました", name)
		}
	}
}

func TestNewBoundaries(t *testing.T) {
	tx := sample(t)
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	for _, tc := range []struct {
		chain, to   string
		amount, fee uint64
	}{
		{"", tx.To, 1, MinFee},
		{tx.ChainID, "ybk", 1, MinFee},
		{tx.ChainID, tx.To, 0, MinFee},
		{tx.ChainID, tx.To, 1, MinFee - 1},
		{tx.ChainID, tx.To, math.MaxUint64 - MinFee + 1, MinFee},
		{tx.ChainID, tx.To, 1, math.MaxUint64},
	} {
		if _, err := New(key, tc.chain, tc.to, tc.amount, tc.fee, 0); err == nil {
			t.Errorf("不正な送金を作成しました %+v", tc)
		}
	}
	if _, err := New(nil, tx.ChainID, tx.To, 1, MinFee, 0); err == nil {
		t.Fatal("秘密鍵なしで署名しました")
	}
	self, err := New(key, tx.ChainID, tx.From, math.MaxUint64-MinFee, MinFee, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := self.Validate(tx.ChainID); err != nil {
		t.Fatal(err)
	}
}
