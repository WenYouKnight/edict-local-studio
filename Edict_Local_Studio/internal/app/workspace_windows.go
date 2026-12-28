package app

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Resolve both handles the same way, including TEMP paths using Windows short names.
func workspacePath(file *os.File) string {
	var buf [1024]uint16
	n, err := windows.GetFinalPathNameByHandle(windows.Handle(file.Fd()), &buf[0], uint32(len(buf)), 0)
	if err != nil || n == 0 || n >= uint32(len(buf)) {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func workspaceFile(file *os.File, path string) bool {
	var info windows.ByHandleFileInformation
	h := windows.Handle(file.Fd())
	if windows.GetFileInformationByHandle(h, &info) != nil || info.NumberOfLinks != 1 ||
		info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_HIDDEN) != 0 {
		return false
	}
	return strings.EqualFold(workspacePath(file), filepath.Clean(path))
}

func workspaceDirectory(root, selected *os.File) bool {
	var rootInfo, selectedInfo windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(root.Fd()), &rootInfo) != nil ||
		windows.GetFileInformationByHandle(windows.Handle(selected.Fd()), &selectedInfo) != nil {
		return false
	}
	return rootInfo.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 &&
		selectedInfo.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 &&
		rootInfo.VolumeSerialNumber == selectedInfo.VolumeSerialNumber &&
		rootInfo.FileIndexHigh == selectedInfo.FileIndexHigh &&
		rootInfo.FileIndexLow == selectedInfo.FileIndexLow
}
