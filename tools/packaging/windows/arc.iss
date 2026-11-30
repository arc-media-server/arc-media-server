#ifndef ArcVersion
  #define ArcVersion "0.1.0"
#endif

[Setup]
AppId=ArcMediaServer
AppName=Arc Media Server
AppPublisher=The Arc Media Server Authors
AppPublisherURL=https://arcmediaserver.org/
AppVersion={#ArcVersion}
DefaultDirName={localappdata}\Programs\Arc Media Server
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
CloseApplications=yes
RestartApplications=no
AppMutex=Local\ArcMediaServerTray
SetupIconFile=arc.ico
OutputDir=..\..\..\bin
OutputBaseFilename=arc-media-server-windows-x64
Compression=lzma2
SolidCompression=yes

[Files]
Source: "..\..\..\bin\ams.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\..\bin\Arc Media Server.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\Arc Media Server\Start Arc Media Server"; Filename: "{app}\Arc Media Server.exe"
Name: "{userprograms}\Arc Media Server\Open Arc in browser"; Filename: "http://127.0.0.1:8099"; IconFilename: "{app}\Arc Media Server.exe"; Flags: excludefromshowinnewinstall

[Run]
Filename: "{app}\Arc Media Server.exe"; Description: "Start Arc Media Server"; Flags: nowait postinstall skipifsilent

[Code]
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then
    RegDeleteValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Run', 'ArcMediaServer');
end;
