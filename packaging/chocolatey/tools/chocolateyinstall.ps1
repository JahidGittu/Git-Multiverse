$ErrorActionPreference = 'Stop'

$packageArgs = @{
  packageName    = 'gitmultiverse'
  unzipLocation  = "$(Split-Path -Parent $MyInvocation.MyCommand.Definition)"
  url64bit       = 'https://github.com/JahidGittu/Git-Multiverse/releases/download/v3.0.2/GitMultiverse-Windows-amd64-3.0.2.zip'
  checksum64     = '1f56ee0c71cefc462f68c6d09d474a4a050dba75a58ef7659d135802cfa7169c'
  checksumType64 = 'sha256'
}

Install-ChocolateyZipPackage @packageArgs