package network

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"

	"github.com/libp2p/go-libp2p/core/control"
	p2pcrypto "github.com/libp2p/go-libp2p/core/crypto"
	net "github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/yabuki-shodai/yabuki-chain/internal/crypto"
)

// ID はノードの P2P 専用秘密鍵からピア ID を求める。
func ID(key ed25519.PrivateKey) (string, error) {
	pub, err := crypto.PublicKey(key)
	if err != nil {
		return "", err
	}
	return PublicID(pub)
}

// PublicID は設定ファイルの小文字16進表記の Ed25519 公開鍵をピア ID に変換する。
func PublicID(publicKey string) (string, error) {
	if !crypto.ValidPublicKey(publicKey) {
		return "", errors.New("P2P 公開鍵の形式が不正です")
	}
	raw, _ := hex.DecodeString(publicKey)
	pub, err := p2pcrypto.UnmarshalEd25519PublicKey(raw)
	if err != nil {
		return "", err
	}
	id, err := peer.IDFromPublicKey(pub)
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

type peers map[peer.ID]bool

func tcpAddress(addr ma.Multiaddr, listen bool) bool {
	protocols := addr.Protocols()
	if len(protocols) != 2 || protocols[1].Code != ma.P_TCP {
		return false
	}
	if listen {
		return protocols[0].Code == ma.P_IP4
	}
	port, err := addr.ValueForProtocol(ma.P_TCP)
	return err == nil && port != "0" && (protocols[0].Code == ma.P_IP4 || protocols[0].Code == ma.P_DNS4)
}

func parseSeeds(self string, seeds []string) ([]peer.AddrInfo, peers, error) {
	if len(seeds) != 2 {
		return nil, nil, errors.New("自分以外の2件のシードが必要です")
	}
	allowed := make(peers)
	var targets []peer.AddrInfo
	for _, seed := range seeds {
		info, err := peer.AddrInfoFromString(seed)
		if err != nil || len(info.Addrs) != 1 || !tcpAddress(info.Addrs[0], false) {
			return nil, nil, errors.New("シードは IPv4 または DNS4 の TCP アドレスとピア ID で指定してください")
		}
		pub, err := info.ID.ExtractPublicKey()
		if err != nil || pub.Type() != p2pcrypto.Ed25519 || info.ID.String() == self || allowed[info.ID] {
			return nil, nil, errors.New("シードに無効または重複したピア ID があります")
		}
		targets = append(targets, *info)
		allowed[info.ID] = true
	}
	return targets, allowed, nil
}

// 接続元の ID は認証後に確定するため、受信時の判定は InterceptSecured で行う。
func (p peers) InterceptAccept(net.ConnMultiaddrs) bool { return true }
func (p peers) InterceptPeerDial(id peer.ID) bool       { return p[id] }
func (p peers) InterceptAddrDial(id peer.ID, _ ma.Multiaddr) bool {
	return p[id]
}
func (p peers) InterceptSecured(_ net.Direction, id peer.ID, _ net.ConnMultiaddrs) bool {
	return p[id]
}
func (p peers) InterceptUpgraded(c net.Conn) (bool, control.DisconnectReason) {
	return p[c.RemotePeer()], 0
}
