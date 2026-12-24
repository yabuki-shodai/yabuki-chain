// Package mempool は未確定の取引を受理順に保持する。
package mempool

import (
	"errors"
	"slices"

	"github.com/yabuki-shodai/yabuki-chain/internal/account"
	"github.com/yabuki-shodai/yabuki-chain/internal/config"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

const Capacity = 1024

// Pool の排他制御は呼び出し元のノードが行う。確定状態が変わるたびに
// 次の Add や Pending の前に Recheck を呼ぶ。
type Pool struct {
	chainID string
	admin   string
	pending []transaction.Transaction
	// 受理済みの取引で変化した口座だけを保持する。
	overlay account.State
}

func New(g config.Genesis) *Pool {
	return &Pool{chainID: g.ChainID, admin: g.AdminAddress, overlay: make(account.State)}
}

// Add は先行する全取引を適用した状態で検証する。先行する入金も利用できる。
func (p *Pool) Add(tx transaction.Transaction, confirmed account.State) error {
	if len(p.pending) >= Capacity {
		return errors.New("未確定取引の件数が上限に達しています")
	}
	// 検証に必要な最大3口座だけを取り出し、失敗時には何も残さない。
	updates := make(account.State, 3)
	for _, addr := range []string{tx.From, tx.To, p.admin} {
		if a, ok := p.overlay[addr]; ok {
			updates[addr] = a
		} else if a, ok := confirmed[addr]; ok {
			updates[addr] = a
		}
	}
	if err := updates.Apply(tx, p.chainID, p.admin); err != nil {
		return err
	}
	for addr, a := range updates {
		p.overlay[addr] = a
	}
	p.pending = append(p.pending, tx)
	return nil
}

func (p *Pool) Pending() []transaction.Transaction {
	return slices.Clone(p.pending)
}

// Recheck は確定済みの取引や、先行取引の除外で実行不能になった取引を取り除く。
func (p *Pool) Recheck(confirmed account.State) {
	previous := p.pending
	p.pending = nil
	clear(p.overlay)
	for _, tx := range previous {
		if err := p.Add(tx, confirmed); err != nil {
			continue
		}
	}
}
