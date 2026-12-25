# Runs once at the first sign-in of the test VM (autounattend.xml). Copies the app and the test game from the test CD,
# then waits in the background (up to 60 minutes) for UTM's guest tools CD and installs them (network driver,
# clipboard, guest agent). UTM attaches that CD only after Windows is installed, because with it attached during
# setup some Windows versions show a black screen. Logs to C:\poecrew-setup.log.
param([switch]$GuestTools)
Start-Transcript -Path 'C:\poecrew-setup.log' -Append | Out-Null
if ($GuestTools) {
  for ($i = 0; $i -lt 360; $i++) {
    $gt = Get-PSDrive -PSProvider FileSystem | ForEach-Object {
      Get-ChildItem -Path $_.Root -Filter 'utm-guest-tools*.exe' -ErrorAction SilentlyContinue
    } | Select-Object -First 1
    if ($gt) {
      Write-Output "Guest tools: $($gt.FullName)"
      Start-Process $gt.FullName -ArgumentList '/S' -Wait
      Write-Output 'Guest tools installed'
      break
    }
    Start-Sleep -Seconds 10
  }
  Stop-Transcript | Out-Null
  exit
}
$cd = (Get-PSDrive -PSProvider FileSystem | Where-Object { Test-Path (Join-Path $_.Root 'LIESMICH.txt') } | Select-Object -First 1).Root
Write-Output "Test-CD: $cd"
Copy-Item (Join-Path $cd 'PoE-Crew') 'C:\PoE-Crew' -Recurse -Force
New-Item -ItemType Directory 'C:\Games' -Force | Out-Null
Copy-Item (Join-Path $cd 'Path of Exile 2') 'C:\Games\' -Recurse -Force
# Mark the app files as downloaded from the internet, like a file from Discord or GitHub, so Windows treats them the
# same way (SmartScreen, Smart App Control). The test game is left unmarked.
Get-ChildItem 'C:\PoE-Crew\*.exe' | ForEach-Object {
  Set-Content -Path $_.FullName -Stream Zone.Identifier -Value "[ZoneTransfer]`r`nZoneId=3"
}
Copy-Item (Join-Path $cd 'LIESMICH.txt') "$env:USERPROFILE\Desktop\PoE-Crew-Test-LIESMICH.txt" -Force
Copy-Item $PSCommandPath 'C:\poecrew-setup-test.ps1' -Force
Start-Process powershell.exe -WindowStyle Hidden -ArgumentList '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', 'C:\poecrew-setup-test.ps1', '-GuestTools'
Stop-Transcript | Out-Null
