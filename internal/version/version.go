package version

import (
	"runtime/debug"
	"strings"
)

var Version string

func init() {
	if Version == "" {
		Version = fromModule()
	}
}

func fromModule() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return "dev"
	}
	return strings.TrimPrefix(info.Main.Version, "v")
}
