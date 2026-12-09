package client

import "errors"

func runWindow(*workflow) error {
	return errors.New("the LoongArch64 release has no desktop app yet. Run encryption-assistant --help to use the command line")
}
