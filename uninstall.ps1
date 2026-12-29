#requires -Version 5.1
[CmdletBinding()]
param(
  [string]$InstallDir = (Join-Path $env:LOCALAPPDATA "openvold"),
  [string]$OpencodeConfig = "",
  [switch]$KeepConfig,
  [switch]$NoRestart
)

$ErrorActionPreference = "Stop"
Write-Host "openvold by voldcore — https://github.com/voldcore/openvold"

function Write-FileUtf8 {
  param([string]$Path, [string]$Text)
  [System.IO.File]::WriteAllText($Path, $Text, (New-Object System.Text.UTF8Encoding($false)))
}

$opencodeDir = $env:USERPROFILE + "\.config\opencode"
if ($env:OPENCODE_CONFIG_DIR) { $opencodeDir = $env:OPENCODE_CONFIG_DIR }
if (-not $OpencodeConfig) { $OpencodeConfig = Join-Path $opencodeDir "opencode.json" }

Write-Host "Останавливаю openvold ..."
Get-Process -Name "openvold" -ErrorAction SilentlyContinue | ForEach-Object {
  try { Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue } catch {}
}
Start-Sleep -Milliseconds 500

$runKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run"
if (Test-Path -LiteralPath $runKey) {
  try {
    if ($null -ne (Get-ItemProperty -Path $runKey -Name "OpenVold" -ErrorAction SilentlyContinue)) {
      Remove-ItemProperty -Path $runKey -Name "OpenVold" -ErrorAction SilentlyContinue
      Write-Host "Removed HKCU Run autostart entry."
    }
  } catch {}
}

try {
  $schtasks = Join-Path $env:SystemRoot "System32\schtasks.exe"
  $null = & $schtasks /Query /TN "OpenVoldService" 2>&1
  if ($LASTEXITCODE -eq 0) {
    $delOutput = & $schtasks /Delete /TN "OpenVoldService" /F 2>&1
    if ($LASTEXITCODE -eq 0) {
      Write-Host "Removed Task Scheduler task OpenVoldService."
    } else {
      Write-Warning "Task Scheduler delete failed ($LASTEXITCODE): $($delOutput -join ' ')"
    }
  }
} catch {
  Write-Warning "Task Scheduler cleanup failed: $($_.Exception.Message)"
}

try {
  $startupDir = [Environment]::GetFolderPath("Startup")
  if (-not $startupDir) { $startupDir = Join-Path $env:APPDATA "Microsoft\Windows\Start Menu\Programs\Startup" }
  $shortcutPath = Join-Path $startupDir "openvold.lnk"
  if (Test-Path -LiteralPath $shortcutPath) {
    Remove-Item -LiteralPath $shortcutPath -Force
    Write-Host "Removed Startup shortcut $shortcutPath."
  }
} catch {
  Write-Warning "Startup shortcut cleanup failed: $($_.Exception.Message)"
}

if (Test-Path -LiteralPath $OpencodeConfig) {
  try {
    $raw = Get-Content -LiteralPath $OpencodeConfig -Raw
    if ($raw -and $raw.Trim()) {
      $oc = $raw | ConvertFrom-Json
      $changed = $false

      if ($null -ne $oc.PSObject.Properties["provider"] -and $null -ne $oc.provider) {
        if ($null -ne $oc.provider.PSObject.Properties["openvold"]) {
          $oc.provider.PSObject.Properties.Remove("openvold")
          $changed = $true
        }
      }
      if ($null -ne $oc.PSObject.Properties["providers"] -and $null -ne $oc.providers) {
        if ($null -ne $oc.providers.PSObject.Properties["openvold"]) {
          $oc.providers.PSObject.Properties.Remove("openvold")
          $changed = $true
        }
      }

      if ($null -ne $oc.PSObject.Properties["plugins"] -and $null -ne $oc.plugins) {
        $kept = @()
        foreach ($item in @($oc.plugins)) {
          $isOurs = $false
          if ($null -ne $item -and -not ($item -is [string])) {
            $pkg = ""
            if ($null -ne $item.PSObject.Properties["package"] -and $null -ne $item.package) { $pkg = [string]$item.package }
            if ($pkg -match "(?i)openvold[\\/]panel$") { $isOurs = $true }
            if ($null -ne $item.PSObject.Properties["options"] -and $null -ne $item.options) {
              if ($null -ne $item.options.PSObject.Properties["openvold"] -and [string]$item.options.openvold -eq "panel") { $isOurs = $true }
            }
          }
          if ($isOurs) { $changed = $true } else { $kept += $item }
        }
        if ($changed) {
          $oc | Add-Member -NotePropertyName "plugins" -NotePropertyValue @($kept) -Force
          if (@($kept).Count -eq 0) {
            $oc.PSObject.Properties.Remove("plugins")
          }
        }
      }

      if ($changed) {
        Copy-Item -LiteralPath $OpencodeConfig -Destination ($OpencodeConfig + ".openvold.bak") -Force
        $newJson = $oc | ConvertTo-Json -Depth 100
        Write-FileUtf8 -Path $OpencodeConfig -Text $newJson
        Write-Host "Из $OpencodeConfig удалены провайдер openvold и плагин панели."
      } else {
        Write-Host "В $OpencodeConfig не найдено записей openvold."
      }
    }
  } catch {
    Write-Warning "Не удалось обновить ${OpencodeConfig}: $($_.Exception.Message)"
    Write-Warning "Удалите вручную провайдер openvold и запись плагина с options.openvold = panel."
  }
}

if (Test-Path -LiteralPath $InstallDir) {
  if ($KeepConfig) {
    foreach ($name in @("openvold.exe", "panel")) {
      $target = Join-Path $InstallDir $name
      if (Test-Path -LiteralPath $target) { Remove-Item -LiteralPath $target -Recurse -Force }
    }
    Write-Host "Удалены бинарник и плагин; конфиг и логи сохранены в $InstallDir."
  } else {
    Remove-Item -LiteralPath $InstallDir -Recurse -Force
    Write-Host "Удалена папка $InstallDir."
  }
} else {
  Write-Host "Папка $InstallDir уже отсутствует."
}

if (-not $NoRestart) {
  $desktopProcs = @(Get-Process -Name "OpenCode" -ErrorAction SilentlyContinue)
  if ($desktopProcs.Count -gt 0) {
    $desktopExe = $null
    foreach ($proc in $desktopProcs) {
      try {
        if ($proc.Path -and (Test-Path -LiteralPath $proc.Path) -and -not $desktopExe) { $desktopExe = $proc.Path }
      } catch {}
    }
    if ($desktopExe) {
      Write-Host "Перезапускаю OpenCode Desktop ..."
      $desktopProcs | ForEach-Object { try { Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue } catch {} }
      Start-Sleep -Seconds 2
      Start-Process -FilePath $desktopExe
    }
  }
}

Write-Host "OpenVold удалён."
