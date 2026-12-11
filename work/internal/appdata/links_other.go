//go:build !windows

package appdata

import "io/fs"

func unsafeLink(info fs.FileInfo) bool {
	return info.Mode()&fs.ModeSymlink != 0
}
