; Pocket MC Proxy kurulum sihirbazı (Inno Setup 6). Yönetici izni gerekmez.
#define AppName "Pocket MC Proxy"
#define AppVer "1.1.1"
[Setup]
AppId={{2B7D4E91-6A3C-4F58-8D12-9C0E5A7B3F64}
AppName={#AppName}
AppVersion={#AppVer}
AppPublisher=Pocket MC
DefaultDirName={localappdata}\Programs\Pocket MC Proxy
DefaultGroupName=Pocket MC Proxy
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=..\out
OutputBaseFilename=PocketMCProxy-{#AppVer}-Setup
SetupIconFile=icon.ico
UninstallDisplayIcon={app}\PocketMCProxy.exe
LicenseFile=terms-tr.txt
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
DisableProgramGroupPage=yes
[Languages]
Name: "turkish"; MessagesFile: "compiler:Languages\Turkish.isl"
[Tasks]
Name: "desktopicon"; Description: "Masaüstüne kısayol oluştur"; GroupDescription: "Ek görevler:"
[Files]
Source: "..\dist\PocketMCProxy.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\pocketmc-tail.exe"; DestDir: "{app}"; Flags: ignoreversion
[Icons]
Name: "{autoprograms}\Pocket MC Proxy"; Filename: "{app}\PocketMCProxy.exe"
Name: "{autodesktop}\Pocket MC Proxy"; Filename: "{app}\PocketMCProxy.exe"; Tasks: desktopicon
[Run]
Filename: "{app}\PocketMCProxy.exe"; Flags: nowait runasoriginaluser skipifnotsilent
Filename: "{app}\PocketMCProxy.exe"; Description: "Pocket MC Proxy'yi başlat"; Flags: nowait postinstall skipifsilent
[UninstallRun]
Filename: "{sys}\taskkill.exe"; Parameters: "/f /im pocketmc-tail.exe"; Flags: runhidden; RunOnceId: "StopSide"
Filename: "{sys}\taskkill.exe"; Parameters: "/f /im PocketMCProxy.exe"; Flags: runhidden; RunOnceId: "StopApp"
[Code]
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var D: String;
begin
  if CurUninstallStep = usPostUninstall then
  begin
    D := ExpandConstant('{userappdata}\PocketMCProxy');
    if DirExists(D) then
      if MsgBox('Pocket MC Proxy kaldırıldı.' + #13#10 + #13#10 + 'Sunucu dünyalarınız, ayarlarınız, indirilen Java ve oyun dosyaları da silinsin mi?' + #13#10 + D + #13#10 + #13#10 + 'EVET: her şey silinir (dünyalar dahil, geri alınamaz)' + #13#10 + 'HAYIR: veriler kalır, yeniden kurunca devam edersiniz', mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES then
        DelTree(D, True, True, True);
  end;
end;
