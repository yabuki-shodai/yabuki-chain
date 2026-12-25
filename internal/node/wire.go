package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/mempool"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

const maxMessage = 1 << 20

type message struct {
	Kind         string                    `json:"kind"`
	Height       uint64                    `json:"height,omitempty"`
	Block        *block.Block              `json:"block,omitempty"`
	Transactions []transaction.Transaction `json:"transactions,omitempty"`
	Approval     *block.Approval           `json:"approval,omitempty"`
}

func encode(m message) ([]byte, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	if len(data) > maxMessage {
		return nil, errors.New("送信サイズが1 MiBを超えています")
	}
	return data, nil
}

func decode(data []byte) (message, error) {
	// 空のオブジェクトや null の配列も、構造体に展開する前に制限する。
	if len(data) > maxMessage || bytes.Count(data, []byte("{")) > block.MaxTransactions+5 ||
		bytes.Count(data, []byte(",")) > block.MaxTransactions*10+32 {
		return message{}, errors.New("受信サイズまたは要素数が上限を超えています")
	}
	var m message
	if err := json.Unmarshal(data, &m); err != nil {
		return message{}, err
	}
	if len(m.Transactions) > mempool.Capacity || m.Block != nil &&
		(len(m.Block.Transactions) > block.MaxTransactions || len(m.Block.Approvals) > 3) {
		return message{}, errors.New("取引か承認の件数が上限を超えています")
	}
	// 内部プロトコルでは送信時と同じ JSON 表現だけを認め、重複や未知の項目も拒否する。
	expected, err := encode(m)
	if err != nil || !bytes.Equal(expected, data) {
		return message{}, errors.New("通信データの形式が不正です")
	}
	return m, nil
}

// Handle は通信層が認証したピアからの要求を処理する。
func (n *Node) Handle(peer string, data []byte) ([]byte, error) {
	m, err := decode(data)
	if err != nil {
		return nil, err
	}
	if peer == "" || m.Approval != nil {
		return nil, errors.New("不正なピアまたは要求です")
	}
	switch m.Kind {
	case "get":
		if m.Height == 0 || m.Block != nil || len(m.Transactions) != 0 {
			break
		}
		b, err := n.store.BlockByHeight(m.Height)
		if errors.Is(err, storage.ErrNotFound) {
			return encode(message{Kind: "block"})
		}
		if err != nil {
			return nil, err
		}
		return encode(message{Kind: "block", Block: &b})
	case "txs":
		if len(m.Transactions) == 0 || m.Block != nil || m.Height != 0 {
			break
		}
		n.receive(m.Transactions)
		return encode(message{Kind: "ack"})
	case "propose":
		b := m.Block
		if b == nil || m.Height != 0 || len(m.Transactions) != 0 ||
			b.Timestamp > time.Now().Unix()+2 || len(b.Approvals) != 1 || b.Approvals[0].Validator != b.Validator {
			break
		}
		vote, err := n.engine.Vote(*b)
		if err != nil {
			return nil, err
		}
		return encode(message{Kind: "vote", Approval: &vote})
	}
	return nil, errors.New("未対応の要求または不正な引数です")
}

// 配信の再試行で届く既知の取引や、先に別の送金で使用された Nonce を除外する。
func (n *Node) receive(txs []transaction.Transaction) {
	n.mu.Lock()
	defer n.mu.Unlock()
	known := make(map[string]bool)
	for _, tr := range n.pool.Pending() {
		known[tr.Hash] = true
	}
	for _, tr := range txs {
		if !known[tr.Hash] && n.pool.Add(tr, n.state) == nil {
			known[tr.Hash] = true
		}
	}
}

func call(ctx context.Context, t Transport, peer string, req message, want string) (message, error) {
	data, err := encode(req)
	if err != nil {
		return message{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	reply, err := t.Call(ctx, peer, data)
	if err != nil {
		return message{}, err
	}
	m, err := decode(reply)
	if err != nil {
		return message{}, err
	}
	if m.Kind != want || m.Height != 0 || len(m.Transactions) != 0 ||
		(m.Block != nil && want != "block") || (m.Approval != nil) != (want == "vote") {
		return message{}, errors.New("要求と応答が一致しません")
	}
	return m, nil
}
