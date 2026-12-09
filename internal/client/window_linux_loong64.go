package client

import "errors"

func runWindow(*workflow) error {
	return errors.New("LoongArch64 发行包仅提供命令行，请运行 encryption-assistant --help")
}
