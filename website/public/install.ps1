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
    # The Ed25519 keys a release may be signed with, and the newest release from before they were signed;
    # internal/platform/release/signature.go holds the same.
    $keys = @('Pex7nlGT6piwbHnc3m4hv3vUM+IKYQRdz4mE1J65AnU=')
    $lastUnsigned = 'v0.3.124-beta'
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
    # Refuses checksums the Nexul maintainers did not sign for this release. Windows has nothing that checks Ed25519, so
    # it takes an openssl, such as Git's, and says so when there is none.
    $checkSignature = {
      $order = { param($t) if ($t -match '^v(\d+)\.(\d+)\.(\d+)(-[\w.-]+)?$') { [version]::new($Matches[1], $Matches[2], $Matches[3], [int](-not $Matches[4])) } else { [version]'99999.0' } }
      if ((& $order $tag) -le (& $order $lastUnsigned)) {
        # Unnamed, only the last one passes, which is the newest until the first signed release is out.
        if (-not $env:NEXUL_VERSION -and $tag -ne $lastUnsigned) { throw "the newest release is $tag, which is not signed; to install it anyway, set `$env:NEXUL_VERSION = '$tag' and run the command again" }
        Write-Host "Nexul $tag is from before releases were signed: it is checked against its checksums only."
        return
      }
      $path = { param($name) Join-Path $tmp $name }
      try { Invoke-WebRequest "$releases/$tag/checksums.txt.sig" -OutFile (& $path sigs) -UseBasicParsing } catch { throw "could not download checksums.txt.sig, the signature of $tag; refusing to install it ($_)" }
      [IO.File]::WriteAllText((& $path version.txt), "$tag`n")
      if ((Get-Content (& $path checksums.txt)) -notcontains "$((Get-FileHash (& $path version.txt) -Algorithm SHA256).Hash.ToLower())  version.txt") { throw "checksums.txt belongs to another release than $tag; refusing to install it" }
      $openssl = @(Get-Command openssl -CommandType Application -ErrorAction SilentlyContinue | ForEach-Object Source) + "$env:ProgramFiles\Git\usr\bin\openssl.exe" | Where-Object { Test-Path $_ } | Select-Object -First 1
      $ssl = { $ErrorActionPreference = 'Continue'; & $openssl @args 2>&1 | Out-Null; $LASTEXITCODE -eq 0 }
      # It checks a signature of its own first: an openssl that cannot must not read as a bad signature.
      $able = $openssl -and (& $ssl genpkey -algorithm ed25519 -out (& $path own.pem)) -and
        (& $ssl pkey -in (& $path own.pem) -pubout -out (& $path own.pub)) -and
        (& $ssl pkeyutl -sign -inkey (& $path own.pem) -rawin -in (& $path checksums.txt) -out (& $path own.sig)) -and
        (& $ssl pkeyutl -verify -pubin -inkey (& $path own.pub) -rawin -in (& $path checksums.txt) -sigfile (& $path own.sig))
      if (-not $able) {
        Write-Host "This computer has no openssl that can check a signature, so nexul $tag is checked against its checksums only. To check it yourself: https://nexul.io/docs/guide/install/#check-a-download-yourself"
        return
      }
      # While the key changes, the file holds a signature by each key, 64 bytes after 64 bytes.
      $sigs = [IO.File]::ReadAllBytes((& $path sigs))
      foreach ($at in 0, 64, 128, 192) {
        if ($sigs.Length -lt $at + 64) { break }
        [IO.File]::WriteAllBytes((& $path sig), [byte[]]$sigs[$at..($at + 63)])
        foreach ($key in $keys) {
          [IO.File]::WriteAllText((& $path key.pem), "-----BEGIN PUBLIC KEY-----`nMCowBQYDK2VwAyEA$key`n-----END PUBLIC KEY-----`n")
          if (& $ssl pkeyutl -verify -pubin -inkey (& $path key.pem) -rawin -in (& $path checksums.txt) -sigfile (& $path sig)) { Write-Host "The signature of nexul $tag is good."; return }
        }
      }
      throw "checksums.txt.sig does not match checksums.txt of $tag; refusing to install it"
    }
    try {
      Write-Host "Downloading nexul $tag (windows/amd64)"
      $file = Join-Path $tmp 'nexul.exe'
      try { Invoke-WebRequest "$releases/$tag/$asset" -OutFile $file -UseBasicParsing } catch { if ("$_" -match 'virus|unwanted') { throw $blocked }; throw }
      Invoke-WebRequest "$releases/$tag/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt') -UseBasicParsing
      . $checkSignature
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
  # Without its comments and indentation, since Windows takes a command line of at most 32,767 characters.
  $script = "$install" -replace '(?m)^\s+(#.*)?', ''
  $command = ($variables + "try { & {`n$script} $arguments } catch { Write-Host `$_ -ForegroundColor Red; Read-Host 'Press Enter to close'; exit 1 }") -join "`n"
  $encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($command))
  Write-Host 'Nexul installs as a Windows service; approve the administrator prompt to continue.'
  $elevated = Start-Process powershell.exe -Verb RunAs -Wait -PassThru -ArgumentList '-NoProfile', '-ExecutionPolicy', 'Bypass', '-EncodedCommand', $encoded
  if ($elevated.ExitCode -ne 0) { throw "the elevated install stopped (exit code $($elevated.ExitCode))" }
} @args
