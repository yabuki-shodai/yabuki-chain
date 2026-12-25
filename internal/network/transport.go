// Package network は登録済みの3ノード間で TCP 上の libp2p ストリームを交換する。
package network

import (
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p"
	p2pcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	net "github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
	rcmgr "github.com/libp2p/go-libp2p/p2p/host/resource-manager"
	"github.com/libp2p/go-libp2p/p2p/transport/tcp"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
)

const (
	MaxMessageSize = 1 << 20
	streamTimeout  = 5 * time.Second
	maxHandlers    = 8
)

// Handler は認証済みの相手のピア ID と要求を受け取る。複数の呼び出しが並行し得る。
type Handler func(peer string, data []byte) ([]byte, error)

type Transport struct {
	host     host.Host
	allowed  peers
	protocol protocol.ID
	handle   Handler
	slots    chan struct{}
	close    func() error
}

// New は他の2ノードの固定シードを登録し、起動直後および切断後に接続を試みる。
// シードの末尾には PublicID で得た相手のピア ID を付ける。
//
//	seeds := []string{"/dns4/node2/tcp/4001/p2p/" + id2, "/dns4/node3/tcp/4001/p2p/" + id3}
//	tr, err := network.New(ctx, identity, "/ip4/0.0.0.0/tcp/4001", seeds, genesis.Hash, handle)
//	if err != nil {
//		return err
//	}
//	defer tr.Close()
//	return node.Run(ctx, tr)
func New(ctx context.Context, key ed25519.PrivateKey, listen string, seeds []string, genesisHash string, handle Handler) (*Transport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !crypto.ValidHash(genesisHash) || handle == nil {
		return nil, errors.New("Genesis ハッシュまたはハンドラが不正です")
	}
	addr, err := ma.NewMultiaddr(listen)
	if err != nil || !tcpAddress(addr, true) {
		return nil, errors.New("待受先には IPv4 または IPv6 の TCP アドレスが必要です")
	}
	self, err := ID(key)
	if err != nil {
		return nil, err
	}
	targets, allowed, err := parseSeeds(self, seeds)
	if err != nil {
		return nil, err
	}
	identity, err := p2pcrypto.UnmarshalEd25519PrivateKey(slices.Clone(key))
	if err != nil {
		return nil, err
	}
	// 同時接続時に発生し得る双方向からのダイヤルと、認証中の接続に余裕を持たせる。
	limits := rcmgr.PartialLimitConfig{
		System:      rcmgr.ResourceLimits{Conns: 8, Streams: 32},
		PeerDefault: rcmgr.ResourceLimits{Conns: 2, Streams: 16},
	}.Build(rcmgr.DefaultLimits.AutoScale())
	resources, err := rcmgr.NewResourceManager(rcmgr.NewFixedLimiter(limits))
	if err != nil {
		return nil, err
	}
	h, err := libp2p.New(libp2p.Identity(identity), libp2p.ListenAddrs(addr),
		libp2p.Transport(tcp.NewTCPTransport), libp2p.DisableRelay(), libp2p.DisableMetrics(),
		libp2p.ConnectionGater(allowed), libp2p.ResourceManager(resources))
	if err != nil {
		return nil, errors.Join(err, resources.Close())
	}
	t := &Transport{
		host: h, allowed: allowed, handle: handle, slots: make(chan struct{}, maxHandlers),
		protocol: protocol.ID("/yabuki/1/" + genesisHash),
	}
	h.Network().Notify(&net.NotifyBundle{
		ConnectedF: func(_ net.Network, c net.Conn) {
			slog.Info("ピアに接続しました", "peer", c.RemotePeer().String())
		},
		DisconnectedF: func(_ net.Network, c net.Conn) {
			slog.Info("ピアとの接続が切れました", "peer", c.RemotePeer().String())
		},
	})
	h.SetStreamHandler(t.protocol, t.serve)
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	for _, target := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t.connect(ctx, target)
		}()
	}
	t.close = sync.OnceValue(func() error {
		cancel()
		wg.Wait()
		return h.Close()
	})
	context.AfterFunc(ctx, func() { t.Close() })
	return t, nil
}

func (t *Transport) Close() error { return t.close() }

func (t *Transport) connect(ctx context.Context, target peer.AddrInfo) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if t.host.Network().Connectedness(target.ID) != net.Connected {
			dial, cancel := context.WithTimeout(ctx, 3*time.Second)
			// 起動順や再起動による一時的な接続失敗は次の周期で再試行する。
			if err := t.host.Connect(dial, target); err != nil && ctx.Err() == nil {
				slog.Debug("シードへの接続を再試行します", "peer", target.ID.String(), "error", err)
			}
			cancel()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (t *Transport) Peers() []string {
	var ids []string
	for _, id := range t.host.Network().Peers() {
		if t.allowed[id] && t.host.Network().Connectedness(id) == net.Connected {
			ids = append(ids, id.String())
		}
	}
	slices.Sort(ids)
	return ids
}

// 各ストリームで要求と応答を1回ずつ送り、片方向の EOF をメッセージ境界にする。
func readMessage(s io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(s, MaxMessageSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxMessageSize {
		return nil, errors.New("受信データが1 MiBを超えています")
	}
	return data, nil
}

func (t *Transport) serve(s net.Stream) {
	select {
	case t.slots <- struct{}{}:
		defer func() { <-t.slots }()
	default:
		s.Reset()
		return
	}
	if err := s.SetDeadline(time.Now().Add(streamTimeout)); err != nil {
		s.Reset()
		return
	}
	request, err := readMessage(s)
	if err != nil {
		s.Reset()
		return
	}
	response, err := t.handle(s.Conn().RemotePeer().String(), request)
	if err != nil || len(response) > MaxMessageSize {
		s.Reset()
		return
	}
	if _, err := s.Write(response); err != nil {
		s.Reset()
		return
	}
	s.Close()
}

// Call は接続済みの相手に1件の要求を送り、対応する応答を返す。
func (t *Transport) Call(ctx context.Context, remote string, data []byte) ([]byte, error) {
	id, err := peer.Decode(remote)
	if err != nil || !t.allowed[id] {
		return nil, errors.New("未登録のピアです")
	}
	if len(data) > MaxMessageSize {
		return nil, errors.New("送信データが1 MiBを超えています")
	}
	ctx, cancel := context.WithTimeout(ctx, streamTimeout)
	defer cancel()
	s, err := t.host.NewStream(net.WithNoDial(ctx, "接続済みのシードだけを使用"), id, t.protocol)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	stop := context.AfterFunc(ctx, func() { s.Reset() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := s.SetDeadline(deadline); err != nil {
		return nil, err
	}
	if _, err := s.Write(data); err != nil {
		s.Reset()
		return nil, err
	}
	if err := s.CloseWrite(); err != nil {
		return nil, err
	}
	return readMessage(s)
}
