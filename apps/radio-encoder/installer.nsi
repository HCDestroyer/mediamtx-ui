; The installer of Nodo Radio Cabina for Windows (NSIS, made by build.sh). It installs for the current user, without
; asking for administrator rights: %LOCALAPPDATA%\Programs\Nodo Radio Cabina, a Start menu entry and a desktop
; shortcut. The settings (%APPDATA%\NodoRadio) are not touched: updating keeps the outputs and the on air.
Unicode true
!include "MUI2.nsh"

Name "Nodo Radio Cabina"
OutFile "dist/nodo-radio-cabina-${VERSION}-setup.exe"
InstallDir "$LOCALAPPDATA\Programs\Nodo Radio Cabina"
RequestExecutionLevel user
SetCompressor /SOLID lzma
BrandingText "Nodo Radio Cabina ${VERSION}"

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "Nodo Radio Cabina"
VIAddVersionKey "FileDescription" "Instalador de Nodo Radio Cabina"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "CompanyName" "Nodo"
VIAddVersionKey "LegalCopyright" "Nodo"

!define MUI_ICON "dist/icon.ico"
!define MUI_UNICON "dist/icon.ico"
; The brand's pictures (scripts/brand/render-radio-installer.cjs), at twice their size for screens with scaling.
!define MUI_HEADERIMAGE
!define MUI_HEADERIMAGE_RIGHT
!define MUI_HEADERIMAGE_BITMAP "dist/installer-header.bmp"
!define MUI_HEADERIMAGE_UNBITMAP "dist/installer-header.bmp"
!define MUI_WELCOMEFINISHPAGE_BITMAP "dist/installer-side.bmp"
!define MUI_FINISHPAGE_RUN "$INSTDIR\nodo-radio-cabina.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Abrir la cabina"

!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "Spanish"

!define UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\NodoRadioCabina"

; closeCabina ends an open cabina, which keeps its files in use. Its FFmpegs end with it (they read its pipe).
!macro closeCabina
  nsExec::Exec 'taskkill /IM nodo-radio-cabina.exe /F'
  Sleep 800
!macroend

Section "Nodo Radio Cabina"
  !insertmacro closeCabina
  SetOutPath "$INSTDIR"
  File "dist/nodo-radio-cabina.exe"
  File "dist/ffmpeg.exe"
  File "dist/LICENSES.txt"
  File "dist/FFMPEG-BUILD.txt"
  File "dist/OPUS-LICENSE.txt"
  File "dist/NUNITO-OFL.txt"
  File "dist/APACHE-2.0.txt"
  WriteUninstaller "$INSTDIR\desinstalar.exe"
  CreateShortcut "$SMPROGRAMS\Nodo Radio Cabina.lnk" "$INSTDIR\nodo-radio-cabina.exe"
  CreateShortcut "$DESKTOP\Nodo Radio Cabina.lnk" "$INSTDIR\nodo-radio-cabina.exe"
  WriteRegStr HKCU "${UNINST}" "DisplayName" "Nodo Radio Cabina"
  WriteRegStr HKCU "${UNINST}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST}" "Publisher" "Nodo"
  WriteRegStr HKCU "${UNINST}" "DisplayIcon" "$INSTDIR\nodo-radio-cabina.exe"
  WriteRegStr HKCU "${UNINST}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST}" "UninstallString" '"$INSTDIR\desinstalar.exe"'
  WriteRegDWORD HKCU "${UNINST}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  !insertmacro closeCabina
  Delete "$INSTDIR\nodo-radio-cabina.exe"
  Delete "$INSTDIR\ffmpeg.exe"
  Delete "$INSTDIR\LICENSES.txt"
  Delete "$INSTDIR\FFMPEG-BUILD.txt"
  Delete "$INSTDIR\OPUS-LICENSE.txt"
  Delete "$INSTDIR\NUNITO-OFL.txt"
  Delete "$INSTDIR\APACHE-2.0.txt"
  Delete "$INSTDIR\desinstalar.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Nodo Radio Cabina.lnk"
  Delete "$DESKTOP\Nodo Radio Cabina.lnk"
  DeleteRegKey HKCU "${UNINST}"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "NodoRadioCabina"
  ; The settings in %APPDATA%\NodoRadio stay: installing again finds the outputs as they were.
SectionEnd
