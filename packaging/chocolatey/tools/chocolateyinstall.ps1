$ErrorActionPreference = 'Stop'

$packageArgs = @{
  packageName    = 'gitmultiverse'
  unzipLocation  = "$(Split-Path -Parent $MyInvocation.MyCommand.Definition)"
  url64bit       = 'https://github.com/JahidGittu/Git-Multiverse/releases/download/v2.5.7/GitMultiverse-Windows-amd64-2.5.7.zip'
  checksum64     = '7223181683b72b63045e19d2342dd84248ac4dfd8a9eb021fc5c594183d8a20f'
  checksumType64 = 'sha256'
}

Install-ChocolateyZipPackage @packageArgs