// Package transaction は状態を参照せずに送金の作成と検証を行う。
package transaction

import (
	"crypto/ed25519"
	"errors"
	"math"

	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
)

const MinFee uint64 = 10_000

type Transaction struct {
	Version   uint64 `json:"version"`
	ChainID   string `json:"chain_id"`
	From      string `json:"from"`
	To        string `json:"to"`
	PublicKey string `json:"public_key"`
	Amount    uint64 `json:"amount"`
	Fee       uint64 `json:"fee"`
	Nonce     uint64 `json:"nonce"`
	Signature string `json:"signature"`
	Hash      string `json:"hash"`
}

// New は秘密鍵に対応する送信元からの送金に署名する。
func New(private ed25519.PrivateKey, chainID, to string, amount, fee, nonce uint64) (Transaction, error) {
	key, err := crypto.PublicKey(private)
	if err != nil {
		return Transaction{}, err
	}
	from, err := crypto.Address(key)
	if err != nil {
		return Transaction{}, err
	}
	tx := Transaction{
		Version: 1, ChainID: chainID, From: from, To: to, PublicKey: key,
		Amount: amount, Fee: fee, Nonce: nonce,
	}
	if err := tx.validateFields(chainID); err != nil {
		return Transaction{}, err
	}
	digest := tx.signingHash()
	tx.Signature, err = crypto.Sign(private, digest)
	if err != nil {
		return Transaction{}, err
	}
	tx.Hash = crypto.Hash("tx", digest, tx.Signature)
	return tx, nil
}

func (tx Transaction) signingHash() string {
	return crypto.Hash("tx-sign", crypto.Uint(tx.Version), tx.ChainID, tx.From, tx.To, tx.PublicKey,
		crypto.Uint(tx.Amount), crypto.Uint(tx.Fee), crypto.Uint(tx.Nonce))
}

func (tx Transaction) validateFields(chainID string) error {
	if tx.Version != 1 {
		return errors.New("未対応の取引バージョンです")
	}
	if tx.ChainID != chainID || !crypto.ValidChainID(chainID) {
		return errors.New("チェーン ID が不正です")
	}
	from, err := crypto.Address(tx.PublicKey)
	if err != nil || tx.From != from {
		return errors.New("送信元と公開鍵が一致しません")
	}
	if !crypto.ValidAddress(tx.To) {
		return errors.New("送金先アドレスが不正です")
	}
	if tx.Amount == 0 || tx.Fee < MinFee || tx.Amount > math.MaxUint64-tx.Fee {
		return errors.New("送金額または手数料が不正です")
	}
	return nil
}

// Validate は送金内容、署名、取引 ID を検証する。残高と Nonce は状態遷移時に照合する。
func (tx Transaction) Validate(chainID string) error {
	if err := tx.validateFields(chainID); err != nil {
		return err
	}
	digest := tx.signingHash()
	if !crypto.Verify(tx.PublicKey, digest, tx.Signature) {
		return errors.New("取引署名が不正です")
	}
	if tx.Hash != crypto.Hash("tx", digest, tx.Signature) {
		return errors.New("取引ハッシュが一致しません")
	}
	return nil
}
