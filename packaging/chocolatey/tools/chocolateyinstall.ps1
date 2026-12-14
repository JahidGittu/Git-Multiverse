$ErrorActionPreference = 'Stop'

$packageArgs = @{
  packageName    = 'gitmultiverse'
  unzipLocation  = "$(Split-Path -Parent $MyInvocation.MyCommand.Definition)"
  url64bit       = 'https://github.com/JahidGittu/Git-Multiverse/releases/download/v2.5.6/GitMultiverse-Windows-amd64-2.5.6.zip'
  checksum64     = 'e7999cb2978b12339ef000d64234369a917b5860bb8f3e58e5d3e38ef1457be5'
  checksumType64 = 'sha256'
}

Install-ChocolateyZipPackage @packageArgs