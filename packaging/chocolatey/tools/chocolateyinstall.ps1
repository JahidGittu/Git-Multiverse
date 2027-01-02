$ErrorActionPreference = 'Stop'

$packageArgs = @{
  packageName    = 'gitmultiverse'
  unzipLocation  = "$(Split-Path -Parent $MyInvocation.MyCommand.Definition)"
  url64bit       = 'https://github.com/JahidGittu/Git-Multiverse/releases/download/v3.0.19/GitMultiverse-Windows-amd64-3.0.19.zip'
  checksum64     = 'e5d0b688f349ac67506ca91946deba9b86adfc46449c1765b33b529356255c9a'
  checksumType64 = 'sha256'
}

Install-ChocolateyZipPackage @packageArgs