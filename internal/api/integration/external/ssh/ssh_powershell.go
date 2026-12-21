package ssh

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"os/exec"
	"strings"
	"unicode/utf16"
)

// EncodedCommand preserves a fixed PowerShell script when the SSH login
// shell is cmd.exe or PowerShell. Binary input remains available on stdin.
func powerShellCommand(script string) string {
	units := utf16.Encode([]rune(script))
	raw := make([]byte, len(units)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(raw[2*i:], u)
	}
	return "powershell.exe -NoProfile -NonInteractive -EncodedCommand " + base64.StdEncoding.EncodeToString(raw)
}

const windowsProbe = `'PI-ENV-PROBE Windows ' + [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()`

func (i sshInstaller) detect(ctx context.Context) (sshPlatform, error) {
	raw, err := i.run(ctx, platformProbe, nil)
	if err == nil && !strings.Contains(raw, "MINGW") && !strings.Contains(raw, "MSYS") &&
		!strings.Contains(raw, "CYGWIN") {
		return parsePlatform(raw)
	}
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() == 255 {
			return sshPlatform{}, err
		}
	}
	probe, err := i.run(ctx, powerShellCommand(windowsProbe), nil)
	if err != nil {
		return sshPlatform{}, err
	}
	return parsePlatform(probe)
}

const winVerify = `
if ((Test-Path -LiteralPath $f -PathType Leaf) -and
    ((Get-BinaryDigest $f) -eq $digest)) {
 'present'
} else {
 'missing'
}`

const winInstall = `
[void][System.IO.Directory]::CreateDirectory($d)
if (([System.IO.File]::GetAttributes($d) -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
 throw 'Unexpected link in pi-env tools path'
}
$t = Join-Path $d ('.pi-env-' + [guid]::NewGuid().ToString() + '.tmp')
$stream = [System.IO.File]::Open($t, [System.IO.FileMode]::CreateNew, [System.IO.FileAccess]::Write)
try {
 try { [Console]::OpenStandardInput().CopyTo($stream) } finally { $stream.Dispose() }
 if ((Get-BinaryDigest $t) -ne $digest) {
  throw 'pi-env upload is corrupt'
 }
 if ([System.IO.File]::Exists($f)) {
  [System.IO.File]::Replace($t,$f,[System.Management.Automation.Language.NullString]::Value)
 } else {
  [System.IO.File]::Move($t,$f)
 }
 'deployed'
} finally {
 if ([System.IO.File]::Exists($t)) { [System.IO.File]::Delete($t) }
}`

func (i sshInstaller) windowsCommands(ctx context.Context, digest string) (launch, check, upload string, err error) {
	shell, err := i.run(ctx, "echo %OS%", nil)
	if err != nil {
		return "", "", "", err
	}
	name := "pi-env-" + digest[:32] + ".exe"
	launch = `& (Join-Path $env:LOCALAPPDATA 'Pi\tools\` + name + `')`
	if strings.Contains(shell, "Windows_NT") {
		launch = `"%LOCALAPPDATA%\Pi\tools\` + name + `"`
	}
	preface := `$ErrorActionPreference = 'Stop'
function Get-BinaryDigest([string]$path) {
 $algorithm = [System.Security.Cryptography.SHA256]::Create()
 try {
  $source = [System.IO.File]::OpenRead($path)
  try {
   return [System.BitConverter]::ToString($algorithm.ComputeHash($source)).Replace('-','')
  } finally { $source.Dispose() }
 } finally { $algorithm.Dispose() }
}
if (-not [System.IO.Path]::IsPathRooted($env:LOCALAPPDATA)) { throw 'Missing LOCALAPPDATA' }
$d = Join-Path $env:LOCALAPPDATA 'Pi\tools'
$f = Join-Path $d '` + name + `'
$digest = '` + digest + `'
`
	return launch, powerShellCommand(preface + winVerify), powerShellCommand(preface + winInstall), nil
}
