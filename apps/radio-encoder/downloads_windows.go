package main

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Downloads is the person's downloads folder.
func (autostart) Downloads() string {
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0); err == nil {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Downloads")
}

// MarkDownloaded gives the file the mark browsers give, so Windows checks it before it runs. A disk without
// alternate streams (FAT) has no place for it.
func (autostart) MarkDownloaded(path string) {
	_ = os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o600)
}

// ShowFile opens the file's folder in the Explorer, with the file chosen.
func (autostart) ShowFile(path string) error {
	dir, err := windows.GetWindowsDirectory()
	if err != nil {
		return err
	}
	exe, err1 := windows.UTF16PtrFromString(filepath.Join(dir, "explorer.exe"))
	args, err2 := windows.UTF16PtrFromString(`/select,"` + path + `"`)
	if err := errors.Join(err1, err2); err != nil {
		return err
	}
	if r, _, _ := procShellExecute.Call(0, 0, uintptr(unsafe.Pointer(exe)), uintptr(unsafe.Pointer(args)), 0, 1); r <= 32 {
		return errors.New("the folder could not be opened")
	}
	return nil
}
