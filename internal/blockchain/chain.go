// Package blockchain は Genesis と、検証済みの親からの状態遷移を扱う。
package blockchain

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/yabuki-shodai/yabuki-chain/internal/account"
	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/config"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

// Genesis は提案順を含む初期設定と全量発行後の状態から高さ0のブロックを生成する。
func Genesis(g config.Genesis) (block.Block, account.State, error) {
	if err := g.Validate(); err != nil {
		return block.Block{}, nil, err
	}
	state, err := account.New(g.AdminAddress)
	if err != nil {
		return block.Block{}, nil, err
	}
	b := block.Block{
		Version: g.Version, Timestamp: g.Timestamp,
		TransactionsRoot: block.TransactionsRoot(nil), StateRoot: state.Root(),
	}
	b.Hash = crypto.Hash("genesis", crypto.Uint(g.Version), g.ChainID, crypto.Uint(uint64(g.Timestamp)),
		g.AdminAddress, g.Validators[0], g.Validators[1], g.Validators[2], b.TransactionsRoot, b.StateRoot)
	return b, state, nil
}

// ValidateGenesis は保存された起点を設定から再生成した値と照合する。
func ValidateGenesis(g config.Genesis, b block.Block) error {
	first, _, err := Genesis(g)
	if err != nil {
		return err
	}
	if b.Height != 0 || b.Hash != first.Hash || b.StateRoot != first.StateRoot ||
		b.Timestamp != first.Timestamp || b.Version != first.Version || b.TransactionsRoot != first.TransactionsRoot ||
		b.PreviousHash != "" || b.Validator != "" || b.Signature != "" ||
		len(b.Approvals) != 0 || len(b.Transactions) != 0 {
		return errors.New("起点のブロックが Genesis と一致しません")
	}
	return nil
}

func checkProposer(g config.Genesis, parent block.Block, key string) error {
	if parent.Height == 0 {
		if err := ValidateGenesis(g, parent); err != nil {
			return err
		}
	} else if err := g.Validate(); err != nil {
		return err
	}
	if key != g.Validators[parent.Height%uint64(len(g.Validators))] {
		return errors.New("指定された提案者の順番ではありません")
	}
	return nil
}

// 途中の送金に失敗しても呼び出し元には部分的な更新を残さない。
func execute(g config.Genesis, parent block.Block, state account.State, txs []transaction.Transaction) (account.State, error) {
	if len(txs) > block.MaxTransactions {
		return nil, errors.New("ブロックの取引件数が上限を超えています")
	}
	if state.Root() != parent.StateRoot {
		return nil, errors.New("親ブロックの状態ルートが一致しません")
	}
	next := maps.Clone(state)
	for i, tx := range txs {
		if err := next.Apply(tx, g.ChainID, g.AdminAddress); err != nil {
			return nil, fmt.Errorf("取引[%d] の適用に失敗しました: %w", i, err)
		}
	}
	return next, nil
}

// Build は全取引が成立する場合だけ提案に署名する。
func Build(g config.Genesis, parent block.Block, state account.State, timestamp int64, txs []transaction.Transaction, private ed25519.PrivateKey) (block.Block, error) {
	key, err := crypto.PublicKey(private)
	if err != nil {
		return block.Block{}, err
	}
	b, err := Draft(g, parent, state, timestamp, txs, key)
	if err != nil {
		return block.Block{}, err
	}
	b.Signature, err = crypto.Sign(private, b.Hash)
	if err != nil {
		return block.Block{}, err
	}
	return b, nil
}

// Draft は取引と提案順を検証し、署名前に永続化できる候補を返す。
func Draft(g config.Genesis, parent block.Block, state account.State, timestamp int64, txs []transaction.Transaction, key string) (block.Block, error) {
	if err := checkProposer(g, parent, key); err != nil {
		return block.Block{}, err
	}
	next, err := execute(g, parent, state, txs)
	if err != nil {
		return block.Block{}, err
	}
	return block.Unsigned(parent, timestamp, next.Root(), txs, key)
}

func validateProposalHeader(g config.Genesis, parent, b block.Block) error {
	if err := checkProposer(g, parent, b.Validator); err != nil {
		return err
	}
	if err := b.Validate(parent); err != nil {
		return err
	}
	for _, approval := range b.Approvals {
		if !slices.Contains(g.Validators, approval.Validator) {
			return errors.New("未登録の承認者です")
		}
	}
	return nil
}

// ValidateHeader は確定ブロックの親参照、提案者、取引ルートと全員の承認を検証する。
// 親のアカウント状態の照合と取引の再実行は行わない。
func ValidateHeader(g config.Genesis, parent, b block.Block) error {
	if len(b.Approvals) != len(g.Validators) {
		return errors.New("全バリデータの承認が必要です")
	}
	return validateProposalHeader(g, parent, b)
}

func validateTransition(g config.Genesis, parent block.Block, state account.State, b block.Block) (account.State, error) {
	next, err := execute(g, parent, state, b.Transactions)
	if err != nil {
		return nil, err
	}
	if b.StateRoot != next.Root() {
		return nil, errors.New("取引の適用結果と状態ルートが一致しません")
	}
	return next, nil
}

// ValidateProposal は承認が揃う前の提案も検証し、全取引を再実行した状態を返す。
func ValidateProposal(g config.Genesis, parent block.Block, state account.State, b block.Block) (account.State, error) {
	if err := validateProposalHeader(g, parent, b); err != nil {
		return nil, err
	}
	return validateTransition(g, parent, state, b)
}

// Apply は登録された全員の承認がある場合だけ確定後の状態を返す。
func Apply(g config.Genesis, parent block.Block, state account.State, b block.Block) (account.State, error) {
	if err := ValidateHeader(g, parent, b); err != nil {
		return nil, err
	}
	return validateTransition(g, parent, state, b)
}
