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
	return pickOpen(owner, current, "Archivo de lo que suena",
		dialogFilter("Archivos de texto (*.txt)", "*.txt", "Todos los archivos (*.*)", "*.*"))
}

// pickAudioFile chooses an audio file or a playlist, for a cart key or a timed event.
func pickAudioFile(owner uintptr, current string) string {
	return pickOpen(owner, current, "Archivo de audio o lista",
		dialogFilter("Audio y listas", "*.mp3;*.m4a;*.aac;*.mp4;*.flac;*.ogg;*.oga;*.opus;*.wav;*.aif;*.aiff;*.m3u;*.m3u8;*.pls",
			"Todos los archivos (*.*)", "*.*"))
}

func pickOpen(owner uintptr, current, dialogTitle string, filter []uint16) string {
	buf := make([]uint16, 1024)
	if current != "" {
		copy(buf[:len(buf)-1], windows.StringToUTF16(filepath.Base(current)))
	}
	title, _ := windows.UTF16PtrFromString(dialogTitle)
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

var (
	procSHBrowseForFolderW   = windows.NewLazySystemDLL("shell32.dll").NewProc("SHBrowseForFolderW")
	procSHGetPathFromIDListW = windows.NewLazySystemDLL("shell32.dll").NewProc("SHGetPathFromIDListW")
	procCoTaskMemFree        = windows.NewLazySystemDLL("ole32.dll").NewProc("CoTaskMemFree")
)

// browseInfo is Windows' BROWSEINFOW.
type browseInfo struct {
	Owner       uintptr
	Root        uintptr
	DisplayName *uint16
	Title       *uint16
	Flags       uint32
	Callback    uintptr
	Param       uintptr
	Image       int32
}

const (
	bifReturnOnlyFSDirs = 0x0001
	bifEditBox          = 0x0010
	bifNewDialogStyle   = 0x0040
)

// pickFolder opens Windows' folder dialog over the window to choose a folder of the library; "" when nothing was
// chosen.
func pickFolder(owner uintptr) string {
	name := make([]uint16, windows.MAX_PATH)
	title, _ := windows.UTF16PtrFromString("Carpeta con la música de la emisora")
	bi := browseInfo{Owner: owner, DisplayName: &name[0], Title: title,
		Flags: bifReturnOnlyFSDirs | bifNewDialogStyle | bifEditBox}
	pidl, _, _ := procSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return ""
	}
	defer procCoTaskMemFree.Call(pidl)
	path := make([]uint16, 32768)
	if ok, _, _ := procSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&path[0]))); ok == 0 {
		return ""
	}
	return windows.UTF16ToString(path)
}
