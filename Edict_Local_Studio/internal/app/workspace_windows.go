package app

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Check the opened object, not just the name observed during directory traversal.
func workspaceFile(file *os.File, path string) bool {
	var info windows.ByHandleFileInformation
	h := windows.Handle(file.Fd())
	if windows.GetFileInformationByHandle(h, &info) != nil || info.NumberOfLinks != 1 ||
		info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		return false
	}
	var buf [1024]uint16
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil || n == 0 || n >= uint32(len(buf)) {
		return false
	}
	actual := strings.TrimPrefix(windows.UTF16ToString(buf[:n]), `\\?\`)
	return strings.EqualFold(actual, filepath.Clean(path))
}
