; The installer of Nodo Enlace for Windows (NSIS, made by build.sh). It installs for the current user, without
; asking for administrator rights: %LOCALAPPDATA%\Programs\Nodo Enlace, a Start menu entry and a desktop
; shortcut. The settings (%APPDATA%\NodoEnlace) are not touched: updating keeps the destination and the use of each network.
Unicode true
!include "MUI2.nsh"

Name "Nodo Enlace"
OutFile "dist/nodo-enlace-${VERSION}-setup.exe"
InstallDir "$LOCALAPPDATA\Programs\Nodo Enlace"
RequestExecutionLevel user
SetCompressor /SOLID lzma
BrandingText "Nodo Enlace ${VERSION}"

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "Nodo Enlace"
VIAddVersionKey "FileDescription" "Instalador de Nodo Enlace"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "CompanyName" "Nodo"
VIAddVersionKey "LegalCopyright" "Nodo"

!define MUI_ICON "dist/icon.ico"
!define MUI_UNICON "dist/icon.ico"
!define MUI_FINISHPAGE_RUN "$INSTDIR\nodo-enlace.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Abrir Nodo Enlace"

!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "Spanish"

!define UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\NodoEnlace"

; closeEnlace ends an open program, which keeps its file in use.
!macro closeEnlace
  nsExec::Exec 'taskkill /IM nodo-enlace.exe /F'
  Sleep 800
!macroend

Section "Nodo Enlace"
  !insertmacro closeEnlace
  SetOutPath "$INSTDIR"
  File "dist/nodo-enlace.exe"
  File "dist/LICENSES.txt"
  File "dist/NUNITO-OFL.txt"
  WriteUninstaller "$INSTDIR\desinstalar.exe"
  CreateShortcut "$SMPROGRAMS\Nodo Enlace.lnk" "$INSTDIR\nodo-enlace.exe"
  CreateShortcut "$DESKTOP\Nodo Enlace.lnk" "$INSTDIR\nodo-enlace.exe"
  WriteRegStr HKCU "${UNINST}" "DisplayName" "Nodo Enlace"
  WriteRegStr HKCU "${UNINST}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST}" "Publisher" "Nodo"
  WriteRegStr HKCU "${UNINST}" "DisplayIcon" "$INSTDIR\nodo-enlace.exe"
  WriteRegStr HKCU "${UNINST}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST}" "UninstallString" '"$INSTDIR\desinstalar.exe"'
  WriteRegDWORD HKCU "${UNINST}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  !insertmacro closeEnlace
  Delete "$INSTDIR\nodo-enlace.exe"
  Delete "$INSTDIR\LICENSES.txt"
  Delete "$INSTDIR\NUNITO-OFL.txt"
  Delete "$INSTDIR\desinstalar.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Nodo Enlace.lnk"
  Delete "$DESKTOP\Nodo Enlace.lnk"
  DeleteRegKey HKCU "${UNINST}"
  ; The settings in %APPDATA%\NodoEnlace stay: installing again finds them as they were.
SectionEnd
