package rpc

import (
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/yabuki-shodai/yabuki-chain/internal/account"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

var invalidParams = &rpcError{-32602, "引数が不正です"}

func result(v any, err error) (any, *rpcError) {
	if errors.Is(err, storage.ErrNotFound) {
		return nil, &rpcError{-32004, "対象が見つかりません"}
	}
	if err != nil {
		slog.Error("RPC のデータ取得に失敗しました", "error", err)
		return nil, &rpcError{-32603, "内部エラーです"}
	}
	return v, nil
}

type chainInfo struct {
	storage.Metrics
	ChainID      string `json:"chain_id"`
	TotalSupply  uint64 `json:"total_supply"`
	MinFee       uint64 `json:"min_fee"`
	AdminAddress string `json:"admin_address"`
	PeerCount    int    `json:"peer_count"`
	PendingCount int    `json:"pending_count"`
}

func (s *server) dispatch(method string, p object) (any, *rpcError) {
	switch method {
	case "getChainInfo", "getBlockHeight", "getPeers", "getValidators":
		if len(p) != 0 {
			return nil, invalidParams
		}
		if method == "getValidators" {
			return s.g.Validators, nil
		}
		if method == "getPeers" {
			return append([]string{}, s.peers.Peers()...), nil
		}
		metrics, err := s.store.Metrics()
		if method == "getBlockHeight" || err != nil {
			return result(metrics.Height, err)
		}
		return chainInfo{
			Metrics: metrics, ChainID: s.g.ChainID, TotalSupply: account.TotalSupply, MinFee: transaction.MinFee,
			AdminAddress: s.g.AdminAddress, PeerCount: len(s.peers.Peers()), PendingCount: len(s.node.Pending()),
		}, nil
	case "getBlockByHeight":
		var height uint64
		if len(p) != 1 || !p.get("height", &height) {
			return nil, invalidParams
		}
		return result(s.store.BlockByHeight(height))
	case "getBlockByHash", "getTransaction":
		var hash string
		if len(p) != 1 || !p.get("hash", &hash) || !crypto.ValidHash(hash) {
			return nil, invalidParams
		}
		if method == "getBlockByHash" {
			return result(s.store.BlockByHash(hash))
		}
		return result(s.store.Transaction(hash))
	case "getBalance", "getNonce":
		var addr string
		if len(p) != 1 || !p.get("address", &addr) || !crypto.ValidAddress(addr) {
			return nil, invalidParams
		}
		a, err := s.store.Account(addr)
		if errors.Is(err, storage.ErrNotFound) {
			return uint64(0), nil
		}
		if method == "getNonce" {
			return result(a.Nonce, err)
		}
		return result(a.Balance, err)
	case "getTransactions":
		var addr string
		var offset uint64
		limit := uint64(20)
		if !p.only("address", "offset", "limit") ||
			p["address"] != nil && (!p.get("address", &addr) || !crypto.ValidAddress(addr)) ||
			p["offset"] != nil && !p.get("offset", &offset) ||
			p["limit"] != nil && (!p.get("limit", &limit) || limit == 0 || limit > 100) {
			return nil, invalidParams
		}
		return result(s.store.History(addr, offset, limit))
	case "sendTransaction":
		var tx transaction.Transaction
		fields, ok := parseObject(p["transaction"])
		if !ok || len(p) != 1 || len(fields) != 10 || !fields.only("version", "chain_id", "from", "to", "public_key", "amount", "fee", "nonce", "signature", "hash") ||
			string(fields["nonce"]) == "null" || json.Unmarshal(p["transaction"], &tx) != nil {
			return nil, invalidParams
		}
		if err := s.node.Submit(tx); err != nil {
			return nil, &rpcError{-32010, "送金が拒否されました"}
		}
		return tx.Hash, nil
	default:
		return nil, &rpcError{-32601, "未対応のメソッドです"}
	}
}
