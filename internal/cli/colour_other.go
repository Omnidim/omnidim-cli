//go:build !windows

package cli

import "os"

func turnOnColour(*os.File) bool { return true }
