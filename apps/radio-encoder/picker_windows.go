package main

import (
	"path/filepath"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetOpenFileNameW = windows.NewLazySystemDLL("comdlg32.dll").NewProc("GetOpenFileNameW")

// openFileName is Windows' OPENFILENAMEW.
type openFileName struct {
	StructSize    uint32
	Owner         uintptr
	Instance      uintptr
	Filter        *uint16
	CustomFilter  *uint16
	MaxCustFilter uint32
	FilterIndex   uint32
	File          *uint16
	MaxFile       uint32
	FileTitle     *uint16
	MaxFileTitle  uint32
	InitialDir    *uint16
	Title         *uint16
	Flags         uint32
	FileOffset    uint16
	FileExtension uint16
	DefExt        *uint16
	CustData      uintptr
	FnHook        uintptr
	TemplateName  *uint16
	Reserved      uintptr
	Reserved2     uint32
	FlagsEx       uint32
}

const (
	ofnNoChangeDir     = 0x00000008
	ofnPathMustExist   = 0x00000800
	ofnFileMustExist   = 0x00001000
	ofnExplorer        = 0x00080000
	ofnDontAddToRecent = 0x02000000
)

// pickTextFile opens Windows' file dialog over the window to choose the text file the broadcast program writes the
// song in; current, if set, is where it starts. It answers "" when nothing was chosen. The page calls it (bound
// functions run on the window's thread, which the dialog needs).
func pickTextFile(owner uintptr, current string) string {
	buf := make([]uint16, 1024)
	if current != "" {
		copy(buf[:len(buf)-1], windows.StringToUTF16(filepath.Base(current)))
	}
	filter := dialogFilter("Archivos de texto (*.txt)", "*.txt", "Todos los archivos (*.*)", "*.*")
	title, _ := windows.UTF16PtrFromString("Archivo de lo que suena")
	ofn := openFileName{
		Owner: owner, Filter: &filter[0], FilterIndex: 1, File: &buf[0], MaxFile: uint32(len(buf)), Title: title,
		Flags: ofnExplorer | ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir | ofnDontAddToRecent,
	}
	if current != "" {
		ofn.InitialDir, _ = windows.UTF16PtrFromString(filepath.Dir(current))
	}
	ofn.StructSize = uint32(unsafe.Sizeof(ofn))
	if ok, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn))); ok == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// dialogFilter is the dialog's list of file types: pairs of name and pattern, each ending in NUL, and the list ends
// in another NUL (windows.StringToUTF16 refuses the NULs, so it is built by hand).
func dialogFilter(pairs ...string) []uint16 {
	var out []uint16
	for _, p := range pairs {
		out = append(out, utf16.Encode([]rune(p))...)
		out = append(out, 0)
	}
	return append(out, 0)
}
