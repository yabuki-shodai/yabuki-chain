// Package account は最小単位で表した残高と次の送金に使う Nonce を管理する。
package account

import (
	"errors"
	"maps"
	"math"
	"sort"

	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

const TotalSupply uint64 = 2_100_000_000_000_000

type Account struct {
	Balance uint64 `json:"balance"`
	Nonce   uint64 `json:"nonce"`
}

type State map[string]Account

// New は Genesis の管理アドレスに全量を割り当てる。
func New(admin string) (State, error) {
	if !crypto.ValidAddress(admin) {
		return nil, errors.New("管理アドレスが不正です")
	}
	return State{admin: {Balance: TotalSupply}}, nil
}

// Root は残高ゼロの口座も含め、アドレス昇順で状態をハッシュする。
func (s State) Root() string {
	addresses := make([]string, 0, len(s))
	for addr := range s {
		addresses = append(addresses, addr)
	}
	sort.Strings(addresses)
	fields := make([]string, 0, len(s)*3)
	for _, addr := range addresses {
		a := s[addr]
		fields = append(fields, addr, crypto.Uint(a.Balance), crypto.Uint(a.Nonce))
	}
	return crypto.Hash("state", fields...)
}

// Apply は引き落としと両方の入金が成功した場合にだけ状態を更新する。
func (s State) Apply(tx transaction.Transaction, chainID, admin string) error {
	if !crypto.ValidAddress(admin) {
		return errors.New("管理アドレスが不正です")
	}
	if err := tx.Validate(chainID); err != nil {
		return err
	}
	sender, ok := s[tx.From]
	if !ok {
		return errors.New("送信元の口座がありません")
	}
	if tx.Nonce != sender.Nonce || sender.Nonce == math.MaxUint64 {
		return errors.New("送信元の Nonce が不正です")
	}
	// 合計のオーバーフローは tx.Validate で検査済み。
	total := tx.Amount + tx.Fee
	if sender.Balance < total {
		return errors.New("手数料を含む送金に必要な残高が不足しています")
	}
	sender.Balance -= total
	sender.Nonce++

	// 同一アドレスへの入出金が重なる場合も直前の結果に加算する。
	updates := State{tx.To: s[tx.To], admin: s[admin]}
	updates[tx.From] = sender
	if err := updates.credit(tx.To, tx.Amount); err != nil {
		return err
	}
	if err := updates.credit(admin, tx.Fee); err != nil {
		return err
	}
	maps.Copy(s, updates)
	return nil
}

func (s State) credit(addr string, amount uint64) error {
	a := s[addr]
	if a.Balance > math.MaxUint64-amount {
		return errors.New("入金による残高のオーバーフローです")
	}
	a.Balance += amount
	s[addr] = a
	return nil
}
