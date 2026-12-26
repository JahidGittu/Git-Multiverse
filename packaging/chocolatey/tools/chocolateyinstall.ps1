$ErrorActionPreference = 'Stop'

$packageArgs = @{
  packageName    = 'gitmultiverse'
  unzipLocation  = "$(Split-Path -Parent $MyInvocation.MyCommand.Definition)"
  url64bit       = 'https://github.com/JahidGittu/Git-Multiverse/releases/download/v3.0.1/GitMultiverse-Windows-amd64-3.0.1.zip'
  checksum64     = '75bbf8fcb305f992cc6cf36cda4d42e53f1b9980bde7b3ea56393f2561f86df1'
  checksumType64 = 'sha256'
}

Install-ChocolateyZipPackage @packageArgs