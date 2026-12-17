$ErrorActionPreference = 'Stop'

$packageArgs = @{
  packageName    = 'gitmultiverse'
  unzipLocation  = "$(Split-Path -Parent $MyInvocation.MyCommand.Definition)"
  url64bit       = 'https://github.com/JahidGittu/Git-Multiverse/releases/download/v3.0.0/GitMultiverse-Windows-amd64-3.0.0.zip'
  checksum64     = '970818d6092348a678d7df0f29d69adad0c398123ada8c0cf803a201b8b1d01d'
  checksumType64 = 'sha256'
}

Install-ChocolateyZipPackage @packageArgs