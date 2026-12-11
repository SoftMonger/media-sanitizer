#ifndef AppVersion
#define AppVersion GetEnv("APP_VERSION")
#endif

#ifndef PackageDir
#define PackageDir GetEnv("PACKAGE_DIR")
#endif

#ifndef OutputDir
#define OutputDir GetEnv("OUTPUT_DIR")
#endif

#ifndef ReadmePath
#define ReadmePath GetEnv("README_EN")
#endif

#ifndef RussianReadmePath
#define RussianReadmePath GetEnv("README_RU")
#endif

#ifndef Arm64
#define Arm64 0
#endif

#if Arm64 == 1
#define ArchSuffix "arm64"
#define ArchitecturesAllowed "arm64"
#else
#define ArchSuffix "x64"
#define ArchitecturesAllowed "x64compatible and not arm64"
#endif

#define AppName "Media Sanitizer"

[Setup]
AppId={{8E0C03B9-719C-4AD4-9D3A-C74A35CF27F8}
AppName={#AppName}
AppVersion={#AppVersion}
AppPublisher=SoftMonger
DefaultDirName={localappdata}\Programs\{#AppName}
DefaultGroupName={#AppName}
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed={#ArchitecturesAllowed}
OutputDir={#OutputDir}
OutputBaseFilename=Media-Sanitizer-Setup-{#ArchSuffix}
UninstallDisplayIcon={app}\media-sanitizer.exe
Compression=lzma2
SolidCompression=yes
WizardStyle=modern

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
Name: "russian"; MessagesFile: "compiler:Languages\Russian.isl"

[CustomMessages]
english.CreateDesktopIcon=Create a desktop shortcut
english.AdditionalShortcuts=Additional shortcuts:
english.LaunchApp=Launch Media Sanitizer
russian.CreateDesktopIcon=Создать ярлык на рабочем столе
russian.AdditionalShortcuts=Дополнительные ярлыки:
russian.LaunchApp=Запустить Media Sanitizer

[Files]
Source: "{#PackageDir}\media-sanitizer.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#PackageDir}\media-sanitizer-api.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#ReadmePath}"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#RussianReadmePath}"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\{#AppName}"; Filename: "{app}\media-sanitizer.exe"
Name: "{autodesktop}\{#AppName}"; Filename: "{app}\media-sanitizer.exe"; Tasks: desktopicon

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalShortcuts}"; Flags: unchecked

[Run]
Filename: "{app}\media-sanitizer.exe"; Description: "{cm:LaunchApp}"; Flags: postinstall nowait skipifsilent
