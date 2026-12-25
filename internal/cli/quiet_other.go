//go:build !darwin && !linux

package cli

import "os"

func hideTypingInForeground(*os.File) func() { return func() {} }
