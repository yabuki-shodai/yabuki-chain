// Package rpc はローカルノードの JSON-RPC 2.0 インターフェースを提供する。
package rpc

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/yabuki-shodai/yabuki-chain/internal/config"
	"github.com/yabuki-shodai/yabuki-chain/internal/node"
	"github.com/yabuki-shodai/yabuki-chain/internal/storage"
)

const (
	maxBody  = 64 << 10
	maxBatch = 16
	maxCalls = 100
)

type server struct {
	g      config.Genesis
	store  *storage.Store
	node   *node.Node
	peers  interface{ Peers() []string }
	slots  chan struct{}
	mu     sync.Mutex
	window time.Time
	calls  int
}

func New(g config.Genesis, store *storage.Store, n *node.Node, peers interface{ Peers() []string }) http.Handler {
	g.Validators = slices.Clone(g.Validators)
	return &server{g: g, store: store, node: n, peers: peers, slots: make(chan struct{}, 8)}
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func failure(id json.RawMessage, code int, msg string) response {
	return response{Version: "2.0", ID: id, Error: &rpcError{code, msg}}
}

func (s *server) allow(count int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.window) >= time.Second {
		s.window = time.Now()
		s.calls = 0
	}
	if count > maxCalls-s.calls {
		return false
	}
	s.calls += count
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Warn("RPC 応答の書き込みに失敗しました", "error", err)
	}
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if header := r.Header.Get("Content-Type"); header != "" {
		if media, _, err := mime.ParseMediaType(header); err != nil || media != "application/json" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		writeJSON(w, 429, failure(nil, -32029, "同時要求数を超えました"))
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			writeJSON(w, 413, failure(nil, -32600, "要求が大きすぎます"))
		} else {
			writeJSON(w, 400, failure(nil, -32700, "要求を読み込めません"))
		}
		return
	}
	body = bytes.TrimSpace(body)
	if !json.Valid(body) {
		writeJSON(w, 200, failure(nil, -32700, "JSON が不正です"))
		return
	}
	batch := body[0] == '['
	calls := []json.RawMessage{body}
	if batch {
		dec := json.NewDecoder(bytes.NewReader(body))
		_, _ = dec.Token()
		calls = nil
		for dec.More() {
			var raw json.RawMessage
			if len(calls) >= maxBatch || dec.Decode(&raw) != nil {
				writeJSON(w, 200, failure(nil, -32600, "バッチが不正です"))
				return
			}
			calls = append(calls, raw)
		}
		if len(calls) == 0 {
			writeJSON(w, 200, failure(nil, -32600, "空のバッチです"))
			return
		}
	}
	if !s.allow(len(calls)) {
		w.Header().Set("Retry-After", "1")
		writeJSON(w, 429, failure(nil, -32029, "呼び出し回数を超えました"))
		return
	}
	var replies []response
	for _, raw := range calls {
		if reply, respond := s.invoke(raw); respond {
			replies = append(replies, reply)
		}
	}
	switch {
	case len(replies) == 0:
		w.WriteHeader(http.StatusNoContent)
	case batch:
		writeJSON(w, 200, replies)
	default:
		writeJSON(w, 200, replies[0])
	}
}

type object map[string]json.RawMessage

// JSON の同名キーや大文字小文字の違いを暗黙に上書きしない。
func parseObject(data json.RawMessage) (object, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return nil, false
	}
	obj := object{}
	for dec.More() {
		k, err := dec.Token()
		key, ok := k.(string)
		var v json.RawMessage
		if err != nil || !ok || obj[key] != nil || dec.Decode(&v) != nil {
			return nil, false
		}
		obj[key] = v
	}
	return obj, true
}

func (o object) only(names ...string) bool {
	for k := range o {
		if !slices.Contains(names, k) {
			return false
		}
	}
	return true
}

func (o object) get(name string, target any) bool {
	return string(o[name]) != "null" && json.Unmarshal(o[name], target) == nil
}

func (s *server) invoke(raw json.RawMessage) (response, bool) {
	o, ok := parseObject(raw)
	var version, method string
	id := o["id"]
	if !ok || !o.only("jsonrpc", "id", "method", "params") || !o.get("jsonrpc", &version) ||
		version != "2.0" || !o.get("method", &method) || (id != nil && !bytes.ContainsAny(id[:1], `"n-0123456789`)) {
		return failure(nil, -32600, "要求が不正です"), true
	}
	params := object{}
	if o["params"] != nil {
		params, ok = parseObject(o["params"])
		if !ok {
			return failure(id, -32602, "引数が不正です"), id != nil
		}
	}
	value, problem := s.dispatch(method, params)
	return response{Version: "2.0", ID: id, Result: value, Error: problem}, id != nil
}
