; MyGo keys its uninstall entry by app identifier. Keep the installed
; directory, including a custom one, and replace its registration last.
!define OldApp "Software\Microsoft\Windows\CurrentVersion\Uninstall\dev.actaviva.app"
!define NewApp "Software\Microsoft\Windows\CurrentVersion\Uninstall\moe.kiwi.actaviva"
Var PreviousFolder

!macro customInit
  ReadRegStr $0 HKCU "${OldApp}" "InstallLocation"
  StrCmp $0 "" done
  ReadRegStr $1 HKCU "${OldApp}" "UninstallString"
  StrCmp $1 '"$0\Uninstall.exe"' 0 done
  IfFileExists "$0\ActaViva.exe" 0 done
  IfFileExists "$0\Uninstall.exe" 0 done
  ReadRegStr $1 HKCU "${NewApp}" "InstallLocation"
  StrCmp $1 "" 0 done
  StrCpy $PreviousFolder $0
  ; NSIS processes /D before .onInit and removes it from $CMDLINE. Keep
  ; explicit directory choices for the same check as the directory page.
  System::Call 'kernel32::GetCommandLineW() w .r2'
  ClearErrors
  ${GetOptions} $2 "/D=" $1
  IfErrors 0 done
  StrCpy $INSTDIR $PreviousFolder
  done:
!macroend

; This hidden section runs after directory selection. OwnFolder needs the
; current key to recognize an existing custom directory as app-owned.
Section -Upgrade
  StrCmp $PreviousFolder "" done
  StrCmp $INSTDIR $PreviousFolder upgrade
  MessageBox MB_OKCANCEL|MB_ICONINFORMATION "ActaViva is installed in $PreviousFolder. Select OK to continue the upgrade in that folder." /SD IDCANCEL IDOK upgrade
  SetErrorLevel 23
  Quit
  upgrade:
  StrCpy $INSTDIR $PreviousFolder
  ClearErrors
  WriteRegStr HKCU "${NewApp}" "InstallLocation" "$PreviousFolder"
  IfErrors 0 done
  SetErrorLevel 24
  Quit
  done:
SectionEnd

!macro customInstall
  !insertmacro previousAssociations 0
  ReadRegStr $0 HKCU "${OldApp}" "InstallLocation"
  StrCmp $0 $INSTDIR 0 done
  ReadRegStr $0 HKCU "${OldApp}" "UninstallString"
  StrCmp $0 '"$INSTDIR\Uninstall.exe"' 0 done
  ReadRegStr $0 HKCU "${NewApp}" "InstallLocation"
  StrCmp $0 $INSTDIR 0 done
  ReadRegStr $0 HKCU "${NewApp}" "UninstallString"
  StrCmp $0 '"$INSTDIR\Uninstall.exe"' 0 done
  ReadRegStr $0 HKCU "${NewApp}" "DisplayName"
  StrCmp $0 "ActaViva" 0 done
  DeleteRegKey HKCU "${OldApp}"
  done:
!macroend

; Open With entries are keyed by ID too. Keep the old classes usable for
; an existing default file association until the app is uninstalled.
!macro previousAssociation ext uninstall
  ReadRegStr $0 HKCU "Software\Classes\dev.actaviva.app.${ext}\shell\open\command" ""
  ${If} $0 == '"$INSTDIR\ActaViva.exe" "%1"'
    DeleteRegValue HKCU "Software\Classes\.${ext}\OpenWithProgids" "dev.actaviva.app.${ext}"
    !if ${uninstall} == 1
      DeleteRegKey HKCU "Software\Classes\dev.actaviva.app.${ext}"
    !endif
  ${EndIf}
!macroend

!macro previousAssociations uninstall
  !insertmacro previousAssociation m4a ${uninstall}
  !insertmacro previousAssociation mp3 ${uninstall}
  !insertmacro previousAssociation wav ${uninstall}
  !insertmacro previousAssociation aac ${uninstall}
  !insertmacro previousAssociation flac ${uninstall}
  !insertmacro previousAssociation ogg ${uninstall}
  !insertmacro previousAssociation opus ${uninstall}
  !insertmacro previousAssociation amr ${uninstall}
  !insertmacro previousAssociation caf ${uninstall}
  !insertmacro previousAssociation aiff ${uninstall}
  !insertmacro previousAssociation mp4 ${uninstall}
  !insertmacro previousAssociation mov ${uninstall}
  !insertmacro previousAssociation m4v ${uninstall}
  !insertmacro previousAssociation mkv ${uninstall}
  !insertmacro previousAssociation webm ${uninstall}
!macroend

!macro customUnInstallBefore
  !insertmacro previousAssociations 1
  ; The user might uninstall before first launch migrates their Run value.
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "dev.actaviva.app"
  ${If} $0 == '"$INSTDIR\ActaViva.exe" --mygo-opened-at-login'
    DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "dev.actaviva.app"
    DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run" "dev.actaviva.app"
  ${EndIf}
!macroend
