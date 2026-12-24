package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"

	"github.com/yabuki-shodai/yabuki-chain/internal/wallet"
)

// walletCommand はパスだけを受け取り、秘密鍵そのものを引数や出力に含めない。
func walletCommand(out io.Writer, args []string) error {
	usage := errors.New(`使い方
  yabuki init
  yabuki node <1|2|3>
  yabuki wallet <create|address> <鍵ファイル>
  yabuki balance <RPC URL> <アドレス>
  yabuki block <RPC URL> <高さ>
  yabuki send <RPC URL> <チェーン ID> <鍵ファイル> <送金先> <YBK>`)
	print := func(value any, err error) error {
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, value)
		return err
	}
	if len(args) == 3 && args[0] == "wallet" {
		switch args[1] {
		case "create":
			return print(wallet.Generate(args[2]))
		case "address":
			return print(wallet.Address(args[2]))
		}
	}
	if len(args) != 3 && len(args) != 6 {
		return usage
	}
	endpoint, err := url.Parse(args[1])
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" ||
		(endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		return errors.New("RPC URL は認証情報やクエリを含まない HTTP または HTTPS の URL で指定してください")
	}
	client := wallet.NewClient(args[1])
	switch {
	case args[0] == "balance" && len(args) == 3:
		return print(client.Balance(args[2]))
	case args[0] == "block" && len(args) == 3:
		height, err := strconv.ParseUint(args[2], 10, 64)
		if err != nil {
			return errors.New("ブロック高は0以上の整数で指定してください")
		}
		b, err := client.BlockByHeight(height)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(b)
	case args[0] == "send" && len(args) == 6:
		amount, err := wallet.ParseAmount(args[5])
		if err != nil {
			return err
		}
		return print(client.Send(args[3], args[2], args[4], amount))
	default:
		return usage
	}
}
