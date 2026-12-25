package wallet

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/block"
	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
	"github.com/yabuki-shodai/yabuki-chain/internal/transaction"
)

type Client struct {
	endpoint string
	http     *http.Client
}

func NewClient(endpoint string) *Client {
	return &Client{endpoint: endpoint, http: &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *Client) call(method string, params, result any) error {
	req, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": method, "params": params,
	})
	if err != nil {
		return err
	}
	resp, err := c.http.Post(c.endpoint, "application/json", bytes.NewReader(req))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("RPC の HTTP ステータスが異常です (%d)", resp.StatusCode)
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	var reply struct {
		Version string          `json:"jsonrpc"`
		ID      int             `json:"id"`
		Result  json.RawMessage `json:"result"`
		Error   json.RawMessage `json:"error"`
	}
	if len(data) > limit || json.Unmarshal(data, &reply) != nil || reply.Version != "2.0" || reply.ID != 1 {
		return errors.New("JSON-RPC 応答が不正です")
	}
	if reply.Error != nil {
		var rpcErr struct {
			Code    *int    `json:"code"`
			Message *string `json:"message"`
		}
		if reply.Result != nil || json.Unmarshal(reply.Error, &rpcErr) != nil || rpcErr.Code == nil || rpcErr.Message == nil {
			return errors.New("JSON-RPC エラー形式が不正です")
		}
		return fmt.Errorf("%s に失敗しました (%d): %q", method, *rpcErr.Code, *rpcErr.Message)
	}
	if bytes.Equal(reply.Result, []byte("null")) || json.Unmarshal(reply.Result, result) != nil {
		return errors.New("RPC の結果が不正です")
	}
	return nil
}

func (c *Client) accountValue(method, address string) (uint64, error) {
	if !crypto.ValidAddress(address) {
		return 0, errors.New("アドレスが不正です")
	}
	var value uint64
	if err := c.call(method, map[string]string{"address": address}, &value); err != nil {
		return 0, err
	}
	return value, nil
}

func (c *Client) Balance(address string) (uint64, error) {
	return c.accountValue("getBalance", address)
}

func (c *Client) Nonce(address string) (uint64, error) {
	return c.accountValue("getNonce", address)
}

func (c *Client) BlockByHeight(height uint64) (block.Block, error) {
	var b block.Block
	if err := c.call("getBlockByHeight", map[string]uint64{"height": height}, &b); err != nil {
		return block.Block{}, err
	}
	if b.Height != height || b.Version != 1 || b.Timestamp < 0 || !crypto.ValidHash(b.Hash) ||
		!crypto.ValidHash(b.StateRoot) || len(b.Transactions) > block.MaxTransactions ||
		b.TransactionsRoot != block.TransactionsRoot(b.Transactions) {
		return block.Block{}, errors.New("取得したブロックが不正です")
	}
	return b, nil
}

// Send はノードの申告したチェーン ID と手数料を確認してからローカルで署名する。
func (c *Client) Send(path, chainID, to string, amount uint64) (string, error) {
	if !crypto.ValidChainID(chainID) || !crypto.ValidAddress(to) || amount == 0 {
		return "", errors.New("チェーン ID、送金先または金額が不正です")
	}
	key, from, err := load(path)
	if err != nil {
		return "", err
	}
	var info struct {
		ChainID string `json:"chain_id"`
		MinFee  uint64 `json:"min_fee"`
	}
	if err := c.call("getChainInfo", struct{}{}, &info); err != nil {
		return "", err
	}
	if info.ChainID != chainID || info.MinFee != transaction.MinFee {
		return "", errors.New("ノードのチェーン ID または最低手数料が一致しません")
	}
	nonce, err := c.Nonce(from)
	if err != nil {
		return "", err
	}
	tx, err := transaction.New(key, chainID, to, amount, info.MinFee, nonce)
	if err != nil {
		return "", err
	}
	var hash string
	if err := c.call("sendTransaction", map[string]transaction.Transaction{"transaction": tx}, &hash); err != nil {
		return "", err
	}
	if hash != tx.Hash {
		return "", errors.New("応答の取引 ID が署名済み取引と一致しません")
	}
	return hash, nil
}
