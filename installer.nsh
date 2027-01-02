; Keep the same per-user verb as internal/management/unlock_windows.go.
!define WinKitUnlock "Software\Classes\*\shell\WinKit.Unlock"
!define WinKitUnlockCommand '"$INSTDIR\WinKit.exe" --unlock "%1"'

!macro customInstall
  ; Keep an existing LegacyDisable value across upgrades.
  WriteRegStr HKCU "${WinKitUnlock}" "MUIVerb" "WinKit 解除占用"
  WriteRegStr HKCU "${WinKitUnlock}" "Icon" '"$INSTDIR\WinKit.exe",0'
  WriteRegStr HKCU "${WinKitUnlock}" "MultiSelectModel" "Single"
  WriteRegStr HKCU "${WinKitUnlock}\command" "" '${WinKitUnlockCommand}'
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
!macroend

!macro customUnInstall
  ; A portable copy may now own the menu entry.
  ReadRegStr $0 HKCU "${WinKitUnlock}\command" ""
  StrCmp $0 '${WinKitUnlockCommand}' 0 winkit_unlock_done
  DeleteRegKey HKCU "${WinKitUnlock}"
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
  winkit_unlock_done:
!macroend
