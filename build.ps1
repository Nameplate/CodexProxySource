param(
    [ValidateSet('windows', 'macos', 'all')]
    [string]$Target = $(if ($IsMacOS) { 'macos' } else { 'windows' }),
    [string]$RCodesign,
    [string]$Stage
)
$ErrorActionPreference = 'Stop'
if ($Target -ne 'windows') {
    if ($Stage) { throw 'Stage is reserved for the Windows compiler' }
    $python = $null
    foreach ($name in @('py','python3','python')) {
        $candidate = Get-Command $name -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
        if (-not $candidate) { continue }
        $prefix = @()
        if ($name -eq 'py') { $prefix = @('-3') }
        & $candidate.Source @prefix -B -c 'import sys;sys.exit(sys.version_info < (3, 9))'
        if ($LASTEXITCODE -eq 0) { $python = $candidate.Source; break }
    }
    if (-not $python) { throw 'Python 3.9 or newer is required for macOS builds' }
    $arguments = @('-B', (Join-Path $PSScriptRoot 'build.py'), '--target', $Target.ToLowerInvariant())
    if ($RCodesign) { $arguments += @('--rcodesign', (Resolve-Path -LiteralPath $RCodesign).Path) }
    & $python @prefix @arguments
    if ($LASTEXITCODE -ne 0) { throw 'Build failed' }
    return
}
if ($RCodesign) { throw '-RCodesign applies only to the macOS target' }
if ($env:OS -ne 'Windows_NT') { throw 'The Windows target requires Windows and .NET Framework 4.8' }
$fx = Join-Path $env:WINDIR 'Microsoft.NET\Framework64\v4.0.30319'
$compiler = Join-Path $fx 'csc.exe'
$output = 'CodexProxy.exe'
if ($Stage) {
    if ($Stage -notmatch '^codexproxy-[a-z0-9_]+$') { throw 'Invalid staging directory' }
    $staging = Join-Path (Join-Path $PSScriptRoot '.build') $Stage
    if (-not (Test-Path -LiteralPath $staging -PathType Container)) { throw 'Missing staging directory' }
    $output = Join-Path $staging $output
}
Push-Location -LiteralPath $PSScriptRoot
try {
    if (-not (Test-Path -LiteralPath 'Switch.ico')) {
        & $compiler /nologo /target:exe /r:System.Drawing.dll /out:IconGen.exe IconGen.cs
        if ($LASTEXITCODE -ne 0) { throw 'Icon compiler failed' }
        & .\IconGen.exe
        if ($LASTEXITCODE -ne 0) { throw 'Icon generation failed' }
    }
    $options = @(
        '/nologo', '/codepage:65001', '/platform:x64', '/optimize+', '/target:winexe',
        "/out:$output", '/win32manifest:App.manifest', '/win32icon:Switch.ico',
        '/resource:Window.xaml,Window.xaml', '/resource:Switch.ico,Switch.ico',
        '/resource:shared\advice.json,advice.json', '/resource:shared\recent.sql,recent.sql',
        "/r:$fx\WPF\PresentationCore.dll", "/r:$fx\WPF\PresentationFramework.dll",
        "/r:$fx\WPF\WindowsBase.dll", "/r:$fx\System.Xaml.dll", '/r:System.Core.dll',
        '/r:System.dll', '/r:System.Xml.dll', '/r:System.Web.Extensions.dll'
    )
    & $compiler @options App.cs Motion.cs Network.cs Doctor.cs Recent.cs Locator.cs Settings.cs shared\Rules.cs
    if ($LASTEXITCODE -ne 0) { throw 'Compilation failed' }
} finally {
    Pop-Location
}
