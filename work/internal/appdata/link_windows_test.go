package appdata_test

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"

	"candle/internal/appdata"
)

func makeDirectoryLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err == nil {
		return
	}
	if err := os.Mkdir(link, 0700); err != nil {
		t.Fatal(err)
	}
	name, err := syscall.UTF16PtrFromString(link)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(handle)
	substitute, err := syscall.UTF16FromString("\\??\\" + target)
	if err != nil {
		t.Fatal(err)
	}
	printName, err := syscall.UTF16FromString(target)
	if err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 16+2*(len(substitute)+len(printName)))
	binary.LittleEndian.PutUint32(data[0:4], 0xa0000003) // IO_REPARSE_TAG_MOUNT_POINT
	binary.LittleEndian.PutUint16(data[4:6], uint16(len(data)-8))
	binary.LittleEndian.PutUint16(data[10:12], uint16((len(substitute)-1)*2))
	binary.LittleEndian.PutUint16(data[12:14], uint16(len(substitute)*2))
	binary.LittleEndian.PutUint16(data[14:16], uint16((len(printName)-1)*2))
	for i, value := range append(substitute, printName...) {
		binary.LittleEndian.PutUint16(data[16+i*2:], value)
	}
	var returned uint32
	if err := syscall.DeviceIoControl(handle, 0x900a4, (*byte)(unsafe.Pointer(&data[0])), uint32(len(data)), nil, 0, &returned, nil); err != nil {
		t.Fatal(err)
	}
}

func TestCleanupFailureRestoresEarlierSourcesAndFiles(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "appdata")
	first := filepath.Join(base, "first", "OpenBar")
	second := filepath.Join(base, "second", "Candle")
	write(t, filepath.Join(first, "settings"), "first original")
	write(t, filepath.Join(second, "a-locked"), "locked original")
	write(t, filepath.Join(second, "z-writable"), "removed before failure")
	name, err := syscall.UTF16PtrFromString(filepath.Join(second, "a-locked"))
	if err != nil {
		t.Fatal(err)
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(handle)
	err = appdata.Migrate([]appdata.Source{
		{Name: "first", Path: first, Destination: root},
		{Name: "second", Path: second, Destination: root},
	})
	if err == nil {
		t.Fatal("locked source cleanup unexpectedly succeeded")
	}
	content(t, filepath.Join(first, "settings"), "first original")
	content(t, filepath.Join(second, "a-locked"), "locked original")
	content(t, filepath.Join(second, "z-writable"), "removed before failure")
	content(t, filepath.Join(root, "settings"), "first original")
	content(t, filepath.Join(root, "a-locked"), "locked original")
	content(t, filepath.Join(root, "z-writable"), "removed before failure")
}
