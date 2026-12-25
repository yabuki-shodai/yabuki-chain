package node

import (
	"context"
	"testing"

	"github.com/yabuki-shodai/yabuki-chain/internal/account"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

// 同じ送信元・Nonce の異なる送金を同時に受けたとき、1件だけが全台で確定する。
func TestCompetingTransfers(t *testing.T) {
	g, keys, nodes := setup(t)
	proposer := nodes[0]
	to, err := crypto.Address(g.Validators[1])
	check(t, err)
	const count = 32
	var attempts []transaction.Transaction
	for i := range count {
		tx, err := transaction.New(keys[0], g.ChainID, to, uint64(i+1), transaction.MinFee, 0)
		check(t, err)
		attempts = append(attempts, tx)
	}
	bad := attempts[0]
	bad.Signature = attempts[1].Signature
	if proposer.Submit(bad) == nil || len(proposer.Pending()) > 0 {
		t.Fatal("別の送金の署名を使った取引を受理しました")
	}
	start := make(chan struct{})
	results := make(chan bool, count)
	for _, tx := range attempts {
		go func() {
			<-start
			results <- proposer.Submit(tx) == nil
		}()
	}
	close(start)
	accepted := 0
	for range count {
		if <-results {
			accepted++
		}
	}
	pending := proposer.Pending()
	if accepted != 1 || len(pending) != 1 {
		t.Fatalf("競合時の受理数 %d、保留数 %d", accepted, len(pending))
	}
	winner := pending[0]
	// 別ノードには競合する取引が先に届いた状況を再現する。
	loser := attempts[winner.Amount%count]
	check(t, nodes[1].Submit(loser))
	ctx := context.Background()
	peers := local{"b": nodes[1], "c": nodes[2]}
	check(t, proposer.propose(ctx, peers, peers.Peers()))
	for _, n := range nodes[1:] {
		check(t, n.syncFrom(ctx, local{"a": proposer}, "a"))
	}
	for _, n := range nodes {
		if n.Submit(winner) == nil || n.Submit(loser) == nil || len(n.Pending()) != 0 {
			t.Fatal("確定済み Nonce の送金が残っています")
		}
		tip, state, err := n.store.Snapshot()
		check(t, err)
		if tip.Height != 1 || tip.Hash != proposer.head().Hash || len(tip.Approvals) != 3 ||
			len(tip.Transactions) != 1 || tip.Transactions[0] != winner || tip.StateRoot != state.Root() {
			t.Fatal("確定ブロックが一致しません")
		}
		// 管理者が送金元のため、手数料は管理者に戻る。
		if len(state) != 2 || state[g.AdminAddress] != (account.Account{Balance: account.TotalSupply - winner.Amount, Nonce: 1}) ||
			state[to] != (account.Account{Balance: winner.Amount}) {
			t.Fatal("総供給量、残高または Nonce が不正です")
		}
	}
}
