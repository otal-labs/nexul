# Installs the nexul command into %ProgramFiles%\Nexul, then runs `nexul install` with this script's arguments.
#   irm https://nexul.io/install.ps1 | iex
#   & ([scriptblock]::Create((irm https://nexul.io/install.ps1))) runner --server <url> --name <name> --code <code>
# Set $env:NEXUL_VERSION = "v0.2.1" first to pin a release; unset, it takes the newest stable release, or the
# newest beta before one exists. Without administrator rights it re-runs itself elevated, carrying the NEXUL_*
# variables and the arguments. A computer (`computer --token <token>`) is the one exception: it installs for whoever
# runs it, into their own %LOCALAPPDATA%\Nexul, and never elevates, since elevating may switch to another account.
# Everything runs in a script block so nothing leaks into the calling session.
& {
  $install = {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    # Windows PowerShell 5.1 can default to TLS versions GitHub no longer accepts.
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $repo = 'otal-labs/nexul'
    $releases = if ($env:NEXUL_RELEASE_URL) { $env:NEXUL_RELEASE_URL } else { "https://github.com/$repo/releases/download" }
    $api = if ($env:NEXUL_API_URL) { $env:NEXUL_API_URL } else { 'https://api.github.com' }
    $personal = $args[0] -eq 'computer'
    $binDir = if ($env:NEXUL_BIN_DIR) { $env:NEXUL_BIN_DIR } elseif ($personal) { Join-Path $env:LOCALAPPDATA 'Nexul' } else { Join-Path $env:ProgramFiles 'Nexul' }
    $pathScope = if ($personal) { 'User' } else { 'Machine' }

    $tag = $env:NEXUL_VERSION
    if (-not $tag) {
      # releases/latest skips prereleases, so before the first stable release the newest beta is the answer.
      try { $tag = (Invoke-RestMethod "$api/repos/$repo/releases/latest").tag_name } catch { $tag = $null }
    }
    if (-not $tag) {
      # GitHub orders the list by tag text (beta.9 above beta.10); take the latest published server (v*) release, never a draft.
      try { $list = Invoke-RestMethod "$api/repos/$repo/releases?per_page=30" } catch {
        throw "GitHub did not say which Nexul release is the newest, often because too many requests came from this address. Try again in an hour, or pick one from https://github.com/$repo/releases, set `$env:NEXUL_VERSION = 'vX.Y.Z' and run the command again. ($_)"
      }
      $tag = @($list) |
        Where-Object { -not $_.draft -and $_.published_at -and $_.tag_name -like 'v*' } |
        Sort-Object { [datetime]$_.published_at } -Descending |
        Select-Object -First 1 -ExpandProperty tag_name
    }
    if (-not $tag) { throw 'could not find a Nexul release' }
    if (-not $tag.StartsWith('v')) { $tag = "v$tag" }

    # Windows on Arm runs the amd64 build under emulation; there is no native arm64 build.
    $asset = 'nexul-windows-amd64.exe'
    $tmp = Join-Path ([IO.Path]::GetTempPath()) ("nexul-" + [guid]::NewGuid())
    New-Item -ItemType Directory -Path $tmp | Out-Null
    # Windows Security can quarantine nexul.exe as it lands, which reads as a file that is gone or "contains a virus".
    $blocked = "Windows Security blocked $asset as it downloaded. Restore it under Windows Security > Virus & threat protection > Protection history (Actions > Allow on device), then run the command again."
    try {
      Write-Host "Downloading nexul $tag (windows/amd64)"
      $file = Join-Path $tmp 'nexul.exe'
      try { Invoke-WebRequest "$releases/$tag/$asset" -OutFile $file -UseBasicParsing } catch { if ("$_" -match 'virus|unwanted') { throw $blocked }; throw }
      Invoke-WebRequest "$releases/$tag/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt') -UseBasicParsing
      $line = Get-Content (Join-Path $tmp 'checksums.txt') | Where-Object { ($_ -split '\s+')[1] -eq $asset } | Select-Object -First 1
      if (-not $line) { throw "checksums.txt lists no $asset" }
      $want = ($line -split '\s+')[0]
      $got = (Get-FileHash $file -Algorithm SHA256 -ErrorAction SilentlyContinue -ErrorVariable unreadable).Hash
      if ("$unreadable" -match 'virus|unwanted' -or -not (Test-Path $file)) { throw $blocked }
      if ($unreadable) { throw "could not read the downloaded $asset`: $unreadable" }
      if ($got -ne $want) { throw "checksum mismatch for $asset; refusing to install it" }
      New-Item -ItemType Directory -Force -Path $binDir | Out-Null
      $exe = Join-Path $binDir 'nexul.exe'
      # A running nexul, as a computer's task runs it, can't be overwritten, but it can be moved aside.
      Remove-Item -Force "$exe.old" -ErrorAction SilentlyContinue
      if ((Test-Path $exe) -and (Get-FileHash $exe -Algorithm SHA256).Hash -ne $want) { Move-Item -Force $exe "$exe.old" }
      if (-not (Test-Path $exe)) { Copy-Item (Join-Path $tmp 'nexul.exe') $exe }
    }
    finally {
      Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
    }

    # Put nexul on the machine PATH (a computer's: the person's own) for new terminals, and on this session's for the
    # install below.
    $scopePath = [Environment]::GetEnvironmentVariable('Path', $pathScope)
    if (-not (($scopePath -split ';') -contains $binDir)) {
      $newPath = if ($scopePath) { "$scopePath;$binDir" } else { $binDir }
      [Environment]::SetEnvironmentVariable('Path', $newPath, $pathScope)
    }
    if (-not (($env:Path -split [IO.Path]::PathSeparator) -contains $binDir)) {
      $env:Path = "$env:Path$([IO.Path]::PathSeparator)$binDir"
    }

    & $exe install @args
    if ($LASTEXITCODE -ne 0) { throw "nexul install stopped (exit code $LASTEXITCODE); fix what it said, then run: nexul install $args" }
  }

  $ErrorActionPreference = 'Stop'
  $principal = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
  if ($args[0] -eq 'computer' -or $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    & $install @args
    return
  }

  # The elevated shell starts with a fresh environment, so the NEXUL_* variables and arguments travel in the command.
  $quote = { "'" + ($args[0] -replace "'", "''") + "'" }
  $variables = @(Get-ChildItem env: | Where-Object Name -like 'NEXUL_*' | ForEach-Object { "`$env:$($_.Name) = $(& $quote $_.Value)" })
  $arguments = @($args | ForEach-Object { & $quote $_ }) -join ' '
  # A failure pauses the elevated window, which would otherwise close before its error could be read.
  $command = ($variables + "try { & {$install} $arguments } catch { Write-Host `$_ -ForegroundColor Red; Read-Host 'Press Enter to close'; exit 1 }") -join "`n"
  $encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($command))
  Write-Host 'Nexul installs as a Windows service; approve the administrator prompt to continue.'
  $elevated = Start-Process powershell.exe -Verb RunAs -Wait -PassThru -ArgumentList '-NoProfile', '-ExecutionPolicy', 'Bypass', '-EncodedCommand', $encoded
  if ($elevated.ExitCode -ne 0) { throw "the elevated install stopped (exit code $($elevated.ExitCode))" }
} @args
