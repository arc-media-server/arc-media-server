$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
Set-Location (Join-Path $PSScriptRoot '../../..')

$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
$revision = git rev-parse HEAD
$version = $env:ARC_VERSION ?? '0.1.0-dev'
$framework = Join-Path $env:WINDIR 'Microsoft.NET/Framework64/v4.0.30319'
$bin = (New-Item -ItemType Directory -Force bin).FullName
$icon = Join-Path $PSScriptRoot 'arc.ico'
$launcherOutput = Join-Path $bin 'Arc Media Server.exe'
$compilerFlags = @(
    '/nologo', '/target:winexe', '/platform:x64', '/optimize+',
    '/reference:System.Windows.Forms.dll', '/reference:System.Drawing.dll',
    "/win32icon:$icon", "/out:$launcherOutput"
)
& (Join-Path $framework 'csc.exe') @compilerFlags (Join-Path $PSScriptRoot 'Launcher.cs')

$resource = Join-Path $PWD 'cmd/ams/arc_windows_amd64.syso'
try {
    # rsrc emits an icon resource object that the Go PE linker can consume directly.
    go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico $icon -o $resource
    go build -trimpath -ldflags "-X main.revision=$revision -X main.version=$version" -o bin/ams.exe ./cmd/ams
} finally {
    Remove-Item -LiteralPath $resource -ErrorAction SilentlyContinue
}

$compiler = Join-Path ${env:ProgramFiles(x86)} 'Inno Setup 6/ISCC.exe'
if (!(Test-Path $compiler)) {
    choco install innosetup --yes --no-progress
}
& $compiler "/DArcVersion=$($version -replace '-dev$', '')" tools/packaging/windows/arc.iss

# Inno Setup installs through a child process and Wait includes its children.
$scratch = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid().ToString())
$install = Join-Path $scratch 'Arc install'
$installer = Join-Path $PWD 'bin/arc-media-server-windows-x64.exe'
try {
    $result = Start-Process -FilePath $installer -ArgumentList @(
        '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', "/DIR=""$install"""
    ) -Wait -PassThru
    if ($result.ExitCode -ne 0) {
        throw "Arc installer failed with exit code $($result.ExitCode)."
    }
    $launcher = Join-Path $install 'Arc Media Server.exe'
    if (!(Test-Path -LiteralPath $launcher)) {
        throw 'The installed tray launcher is missing.'
    }
    node tools/packaging/smoke.mjs (Join-Path $install 'ams.exe')
} finally {
    $uninstaller = Join-Path $install 'unins000.exe'
    if (Test-Path $uninstaller) {
        $result = Start-Process $uninstaller '/VERYSILENT /SUPPRESSMSGBOXES /NORESTART' -Wait -PassThru
        if ($result.ExitCode -ne 0 -or (Test-Path (Join-Path $install 'ams.exe'))) {
            throw "Arc uninstaller failed with exit code $($result.ExitCode)."
        }
    }
    if (Test-Path $scratch) {
        Remove-Item -LiteralPath $scratch -Recurse -Force
    }
}
