//go:build !darwin && !linux

package cli

import "os"

func hideTyping(*os.File) func() { return func() {} }
