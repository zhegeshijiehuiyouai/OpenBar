//go:build !windows

package appdata_test

import (
	"os"
	"testing"
)

func makeDirectoryLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}
