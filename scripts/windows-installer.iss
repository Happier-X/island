#ifndef IslandVersion
  #error IslandVersion is required
#endif
#ifndef IslandExecutable
  #error IslandExecutable is required
#endif
#ifndef IslandAppID
  #define IslandAppID "HappierX.Island"
#endif
#ifndef IslandAppName
  #define IslandAppName "浮岛"
#endif

[Setup]
AppId={#IslandAppID}
AppName={#IslandAppName}
AppVersion={#IslandVersion}
AppPublisher=Happier-X
AppPublisherURL=https://github.com/Happier-X/island
DefaultDirName={localappdata}\Programs\Island
DisableDirPage=yes
UsePreviousAppDir=no
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
OutputBaseFilename=Island-Setup
UninstallDisplayIcon={app}\Island.exe
AppMutex=Local\{#IslandAppID}.Release
SetupMutex=Local\{#IslandAppID}.Setup
CloseApplications=no
RestartApplications=no
Compression=lzma2
SolidCompression=yes

[Files]
Source: "{#IslandExecutable}"; DestDir: "{app}"; DestName: "Island.exe"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\{#IslandAppName}"; Filename: "{app}\Island.exe"; WorkingDir: "{app}"

[Run]
Filename: "{app}\Island.exe"; Description: "启动浮岛"; WorkingDir: "{app}"; Flags: nowait postinstall skipifsilent
