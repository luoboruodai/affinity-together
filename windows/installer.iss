#ifndef AppVersion
  #error AppVersion must be set by the release build.
#endif
#ifndef SourceDir
  #error SourceDir must name the verified Windows release directory.
#endif
#ifndef OutputDir
  #error OutputDir must be set by the release build.
#endif
[Setup]
AppId={{E8E38BCD-B818-4F99-9EB3-32B6A517C692}
AppName=Affinity Together
AppVersion={#AppVersion}
SetupIconFile={#SourceDir}\icon.ico
AppPublisher=Affinity Together
DefaultDirName={localappdata}\Programs\Affinity Together
DefaultGroupName=Affinity Together
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
DisableProgramGroupPage=yes
DisableDirPage=auto
OutputDir={#OutputDir}
OutputBaseFilename=Affinity-Together-{#AppVersion}-Windows-x64-Setup
UninstallDisplayName=Affinity Together
UninstallDisplayIcon={app}\Together.exe
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
SetupLogging=yes
CloseApplications=yes
RestartApplications=no
[Files]
Source: "{#SourceDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs
[Icons]
Name: "{autoprograms}\Affinity Together"; Filename: "{app}\Together.exe"; WorkingDir: "{app}"
[Run]
Filename: "{app}\Together.exe"; Description: "打开 Affinity Together"; Flags: nowait postinstall skipifsilent
