package app

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// A thumbnail read may overlap a rename or cleanup. Let Windows keep our
// handle valid without preventing the publisher from replacing the file.
func openCoverFile(path string) (*os.File, error) {
	name, err := dropMovePath(path)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(handle), path), nil
}

// Keep the volume and file index in the checkpoint. An unrelated VPK may
// occupy the same name with the same timestamp and size after a restart.
func coverFileID(file *os.File) string {
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info) != nil {
		return ""
	}
	return fmt.Sprintf("%08x-%08x%08x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow)
}
