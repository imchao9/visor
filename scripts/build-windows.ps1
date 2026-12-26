# Run from PowerShell 7 on Windows x64 with Go and Visual Studio C++ tools.
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$env:GOTOOLCHAIN = 'local'
$env:GOARCH = 'amd64'
$env:CGO_ENABLED = '0'
$root = Split-Path $PSScriptRoot -Parent
$stage = $null
Push-Location $root
try {
    if (-not (Get-Command cl.exe -ErrorAction SilentlyContinue)) {
        $vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
        $vs = & $vswhere -latest -products '*' -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
        if (-not $vs) { throw 'Install Visual Studio Desktop development with C++ and the Windows SDK.' }
        & "$vs\Common7\Tools\Launch-VsDevShell.ps1" -SkipAutomaticLocation -Arch amd64 -HostArch amd64
    }
    $metadata = (Get-Content VERSION.json -Raw | ConvertFrom-Json).windows
    $version = $metadata.version
    $build = $metadata.build
    if (-not $version -or -not $build) { throw 'Missing Windows version metadata' }
    $stage = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString()))
    $out = New-Item -ItemType Directory -Path "$stage\Visor"
    $dist = New-Item -ItemType Directory -Force -Path "$root\dist"
    $zip = "$dist\Visor-windows-x64.zip"
    $client = 'github.com/imchao9/visor/daemon/internal/client'
    go run ./windows-client/package icon "$out\Visor.ico"
    go build -trimpath -ldflags "-H=windowsgui -s -w" -o "$out\Visor.exe" ./windows-client
    go build -trimpath -ldflags "-s -w -X $client.BuildVersion=$version -X $client.BuildNumber=$build" -o "$out\visor-daemon.exe" ./daemon/cmd/daemon
    $options = @('/nologo','/std:c++17','/EHsc','/O2','/MT','/utf-8','/D_WIN32_WINNT=0x0A00')
    cl.exe @options windows-client/capture/annex_test.cpp "/Fo$stage\test.obj" "/Fe$stage\test.exe"
    & "$stage\test.exe"
    cl.exe @options windows-client/capture/main.cpp "/Fo$stage\capture.obj" "/Fe$out\visor-capture.exe" /link d3d11.lib dxgi.lib mfplat.lib mfuuid.lib strmiids.lib wmcodecdspuuid.lib uuid.lib ole32.lib oleaut32.lib user32.lib gdi32.lib
    Copy-Item windows-client/README-Windows.txt $out
    $files = 'Visor.exe','Visor.ico','visor-daemon.exe','visor-capture.exe','README-Windows.txt' |
        ForEach-Object { Join-Path $out $_ }
    Compress-Archive -LiteralPath $files -DestinationPath $zip -Force
    go run ./windows-client/package check $zip
    Get-FileHash $zip -Algorithm SHA256
} finally {
    Pop-Location
    if ($null -ne $stage) {
        Remove-Item -LiteralPath $stage.FullName -Recurse -Force
    }
}
