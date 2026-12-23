; The installer of Nodo Play for Windows (NSIS, made by build.sh). It installs for the current user, without asking
; for administrator rights: %LOCALAPPDATA%\Programs\Nodo Play, a Start menu entry and a desktop shortcut.
Unicode true
!include "MUI2.nsh"

Name "Nodo Play"
OutFile "dist/nodo-play-${VERSION}-setup.exe"
InstallDir "$LOCALAPPDATA\Programs\Nodo Play"
RequestExecutionLevel user
SetCompressor /SOLID lzma
BrandingText "Nodo Play ${VERSION}"

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "Nodo Play"
VIAddVersionKey "FileDescription" "Instalador de Nodo Play"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "CompanyName" "Nodo"
VIAddVersionKey "LegalCopyright" "Nodo"

!define MUI_ICON "dist/icon.ico"
!define MUI_UNICON "dist/icon.ico"
!define MUI_FINISHPAGE_RUN "$INSTDIR\nodo-play.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Abrir Nodo Play"

!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "Spanish"

!define UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\NodoPlay"

Section "Nodo Play"
  ; An open Nodo Play keeps its files in use: close it first.
  nsExec::Exec 'taskkill /IM nodo-play.exe /F'
  Sleep 500
  SetOutPath "$INSTDIR"
  File "dist/nodo-play.exe"
  File "dist/ffmpeg.exe"
  File "dist/LICENSES.txt"
  File "dist/FFMPEG-BUILD.txt"
  WriteUninstaller "$INSTDIR\desinstalar.exe"
  CreateShortcut "$SMPROGRAMS\Nodo Play.lnk" "$INSTDIR\nodo-play.exe"
  CreateShortcut "$DESKTOP\Nodo Play.lnk" "$INSTDIR\nodo-play.exe"
  WriteRegStr HKCU "${UNINST}" "DisplayName" "Nodo Play"
  WriteRegStr HKCU "${UNINST}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST}" "Publisher" "Nodo"
  WriteRegStr HKCU "${UNINST}" "DisplayIcon" "$INSTDIR\nodo-play.exe"
  WriteRegStr HKCU "${UNINST}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST}" "UninstallString" '"$INSTDIR\desinstalar.exe"'
  WriteRegDWORD HKCU "${UNINST}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  nsExec::Exec 'taskkill /IM nodo-play.exe /F'
  Sleep 500
  Delete "$INSTDIR\nodo-play.exe"
  Delete "$INSTDIR\ffmpeg.exe"
  Delete "$INSTDIR\LICENSES.txt"
  Delete "$INSTDIR\FFMPEG-BUILD.txt"
  Delete "$INSTDIR\desinstalar.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Nodo Play.lnk"
  Delete "$DESKTOP\Nodo Play.lnk"
  DeleteRegKey HKCU "${UNINST}"
  ; The servers and the TV's data in %LOCALAPPDATA%\NodoPlay stay: installing again finds them.
SectionEnd
