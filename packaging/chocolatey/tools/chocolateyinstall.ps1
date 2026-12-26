$ErrorActionPreference = 'Stop'

$packageArgs = @{
  packageName    = 'gitmultiverse'
  unzipLocation  = "$(Split-Path -Parent $MyInvocation.MyCommand.Definition)"
  url64bit       = 'https://github.com/JahidGittu/Git-Multiverse/releases/download/v3.0.3/GitMultiverse-Windows-amd64-3.0.3.zip'
  checksum64     = '00d7f29cff397258c2fc5059f1cbb8b6db961b9bbb197191de2adf408eb68642'
  checksumType64 = 'sha256'
}

Install-ChocolateyZipPackage @packageArgs