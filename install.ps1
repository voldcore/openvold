#requires -Version 5.1
[CmdletBinding()]
param(
  [string]$InstallDir = (Join-Path $env:LOCALAPPDATA "openvold"),
  [string]$Version = "",
  [string]$OpencodeConfig = "",
  [string]$SourceDir = "",
  [switch]$NoRestart,
  [switch]$KeepAutoOff
)

$ErrorActionPreference = "Stop"
Write-Host "openvold by voldcore — https://github.com/voldcore/openvold"
[System.Net.ServicePointManager]::SecurityProtocol = [System.Net.SecurityProtocolType]::Tls12

$ApiPort = 18080
$ControlPort = 18081
$ApiBase = "http://127.0.0.1:$ApiPort"
$ControlUrl = "http://127.0.0.1:$ControlPort"

function New-HexString {
  param([int]$Bytes)
  $buffer = New-Object byte[] $Bytes
  $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
  $rng.GetBytes($buffer)
  $rng.Dispose()
  return ([System.BitConverter]::ToString($buffer) -replace "-", "").ToLowerInvariant()
}

function Write-FileUtf8 {
  param([string]$Path, [string]$Text)
  [System.IO.File]::WriteAllText($Path, $Text, (New-Object System.Text.UTF8Encoding($false)))
}

function Get-ModelDisplayName {
  param([string]$Id)
  if ($Id -eq "deepseek-v4.1-flash-free") { return "DeepSeek V4.1 Flash 1214" }
  $brands = @{
    "deepseek" = "DeepSeek"; "glm" = "GLM"; "grok" = "Grok"; "kimi" = "Kimi"; "qwen" = "Qwen";
    "hy" = "HY"; "mimo" = "MiMo"; "nemotron" = "Nemotron"; "subq" = "SubQ"; "muse" = "Muse";
    "flint" = "Flint"; "iceman" = "Iceman"; "gpt" = "GPT"; "llama" = "Llama"; "mistral" = "Mistral";
    "gemini" = "Gemini"; "claude" = "Claude"; "minimax" = "MiniMax"; "step" = "Step"; "ernie" = "ERNIE";
    "vl" = "VL"; "ai" = "AI"; "pro" = "Pro"; "max" = "Max"; "mini" = "Mini"; "nano" = "Nano"
  }
  $parts = $Id -split "-"
  $out = @()
  foreach ($part in $parts) {
    if ($part -eq "free" -or $part -eq "") { continue }
    $lower = $part.ToLowerInvariant()
    if ($brands.ContainsKey($lower)) { $out += $brands[$lower]; continue }
    if ($part -match "^[a-z](\d.*)?$") {
      $out += ($part.Substring(0, 1).ToUpperInvariant() + $part.Substring(1))
    } else {
      $out += $part
    }
  }
  $name = ($out -join " ").Trim()
  if (-not $name) { return $Id }
  return $name
}

function Get-LiveModels {
  param([string]$ApiBaseUrl, [string]$ServerKey)
  $fallbackIds = @(
    "deepseek-v4.1-flash-free",
    "flint-v1.1-free",
    "hy4-flash-free",
    "iceman-free",
    "mimo-v2.6-flash-free",
    "nemotron-3.5-super-vl-free",
    "subq-savant-1.4-free",
    "muse-ember-1.1-free",
    "nemotron-3.5-lightning-free"
  )
  $live = @()
  for ($attempt = 0; $attempt -lt 20; $attempt++) {
    try {
      $resp = Invoke-RestMethod -Uri "$ApiBaseUrl/v1/models" -Headers @{ Authorization = "Bearer $ServerKey" } -TimeoutSec 20
      if ($resp -and $resp.data) {
        $items = @($resp.data)
        $withId = @($items | Where-Object { $_.id })
        if ($withId.Count -gt 0) {
          $live = $withId
          break
        }
      }
    } catch {
      if ($attempt -eq 19) { Write-Warning "Не удалось получить живой список моделей: $($_.Exception.Message)" }
    }
    Start-Sleep -Seconds 2
  }

  $models = [ordered]@{}
  $haveDeepSeek = $false

  foreach ($item in $live) {
    $id = [string]$item.id
    if (-not $id) { continue }
    $entry = [ordered]@{}
    $display = Get-ModelDisplayName $id
    $entry["name"] = $display

    $meta = $null
    if ($null -ne $item.PSObject.Properties["metadata"]) { $meta = $item.metadata }

    $context = 0
    $output = 0
    $toolCall = $false
    $reasoning = $false
    if ($null -ne $item.PSObject.Properties["context_window"] -and $item.context_window) { $context = [int64]$item.context_window }
    if ($context -le 0 -and $meta -and $null -ne $meta.PSObject.Properties["context_window"] -and $meta.context_window) { $context = [int64]$meta.context_window }
    if ($null -ne $item.PSObject.Properties["max_output"] -and $item.max_output) { $output = [int64]$item.max_output }
    if ($output -le 0 -and $meta -and $null -ne $meta.PSObject.Properties["max_output"] -and $meta.max_output) { $output = [int64]$meta.max_output }
    if ($null -ne $item.PSObject.Properties["tool_call"] -and $item.tool_call -eq $true) { $toolCall = $true }
    if (-not $toolCall -and $meta -and $null -ne $meta.PSObject.Properties["tool_call"] -and $meta.tool_call -eq $true) { $toolCall = $true }
    if ($null -ne $item.PSObject.Properties["reasoning"] -and $item.reasoning -eq $true) { $reasoning = $true }
    if (-not $reasoning -and $meta -and $null -ne $meta.PSObject.Properties["reasoning"] -and $meta.reasoning -eq $true) { $reasoning = $true }

    if ($id -eq "deepseek-v4.1-flash-free") {
      $entry["name"] = "DeepSeek V4.1 Flash 1214"
      $context = 200000
      $haveDeepSeek = $true
      $toolCall = $true
      $reasoning = $true
    }

    if ($context -gt 0) {
      $limit = [ordered]@{ context = $context }
      if ($output -gt 0) { $limit["output"] = $output } else { $limit["output"] = 32000 }
      $entry["limit"] = $limit
    } elseif ($id -eq "deepseek-v4.1-flash-free") {
      $entry["limit"] = [ordered]@{ context = 200000; output = 32000 }
    }

    if ($toolCall) { $entry["tool_call"] = $true }
    if ($reasoning) { $entry["reasoning"] = $true }

    $cost = $null
    if ($null -ne $item.PSObject.Properties["cost"] -and $item.cost) { $cost = $item.cost }
    elseif ($meta -and $null -ne $meta.PSObject.Properties["cost"] -and $meta.cost) { $cost = $meta.cost }
    if ($cost) {
      $costOut = [ordered]@{}
      foreach ($field in @("input", "output", "cache_read", "cache_write")) {
        if ($null -ne $cost.PSObject.Properties[$field] -and $null -ne $cost.$field) {
          $costOut[$field] = [double]$cost.$field
        }
      }
      if ($costOut.Count -gt 0) { $entry["cost"] = $costOut }
    }

    $models[$id] = [pscustomobject]$entry
  }

  if ($models.Count -eq 0) {
    Write-Warning "Живой список моделей недоступен, использую встроенный список."
    foreach ($id in $fallbackIds) {
      $entry = [ordered]@{
        name  = (Get-ModelDisplayName $id)
        limit = [ordered]@{ context = 200000; output = 32000 }
      }
      if ($id -like "*-free") { $entry["tool_call"] = $true }
      if ($id -eq "deepseek-v4.1-flash-free") { $entry["reasoning"] = $true }
      $models[$id] = [pscustomobject]$entry
    }
  } elseif (-not $haveDeepSeek) {
    $models["deepseek-v4.1-flash-free"] = [pscustomobject][ordered]@{
      name       = "DeepSeek V4.1 Flash 1214"
      limit      = [ordered]@{ context = 200000; output = 32000 }
      tool_call  = $true
      reasoning  = $true
    }
  }

  return $models
}

function Update-ProviderEntry {
  param($Config, [string]$ApiBaseUrl, [string]$ServerKey, $Models)
  $hasProviders = $null -ne $Config.PSObject.Properties["providers"]
  $hasProvider = $null -ne $Config.PSObject.Properties["provider"]
  $useV2 = $hasProviders -and -not $hasProvider

  if ($useV2) {
    if ($null -eq $Config.providers) {
      $Config | Add-Member -NotePropertyName "providers" -NotePropertyValue ([pscustomobject]@{}) -Force
    }
    $entry = [pscustomobject][ordered]@{
      name     = "OpenVold"
      package  = "aisdk:@ai-sdk/openai-compatible"
      settings = [pscustomobject][ordered]@{
        apiKey  = $ServerKey
        baseURL = "$ApiBaseUrl/v1"
      }
      models   = $Models
    }
    $Config.providers | Add-Member -NotePropertyName "openvold" -NotePropertyValue $entry -Force
  } else {
    if (-not $hasProvider -or $null -eq $Config.provider) {
      $Config | Add-Member -NotePropertyName "provider" -NotePropertyValue ([pscustomobject]@{}) -Force
    }
    $entry = [pscustomobject][ordered]@{
      name    = "OpenVold"
      npm     = "@ai-sdk/openai-compatible"
      options = [pscustomobject][ordered]@{
        apiKey  = $ServerKey
        baseURL = "$ApiBaseUrl/v1"
      }
      models  = $Models
    }
    $Config.provider | Add-Member -NotePropertyName "openvold" -NotePropertyValue $entry -Force
  }
}

function Update-PluginEntry {
  param($Config, [string]$PanelPath, [string]$ControlUrlValue, [string]$Token)
  $normalizedPanel = ($PanelPath -replace "\\", "/").TrimEnd("/")
  $newEntry = [pscustomobject][ordered]@{
    package = $normalizedPanel
    options = [pscustomobject][ordered]@{
      openvold   = "panel"
      controlUrl = $ControlUrlValue
      token      = $Token
    }
  }
  $existing = @()
  if ($null -ne $Config.PSObject.Properties["plugins"] -and $null -ne $Config.plugins) {
    $existing = @($Config.plugins)
  }
  $kept = @()
  foreach ($item in $existing) {
    $isOurs = $false
    if ($null -ne $item -and -not ($item -is [string])) {
      $pkg = ""
      if ($null -ne $item.PSObject.Properties["package"] -and $null -ne $item.package) { $pkg = [string]$item.package }
      if ($pkg -match "(?i)openvold[\\/]panel$") { $isOurs = $true }
      if ($null -ne $item.PSObject.Properties["options"] -and $null -ne $item.options) {
        if ($null -ne $item.options.PSObject.Properties["openvold"] -and [string]$item.options.openvold -eq "panel") { $isOurs = $true }
      }
    }
    if (-not $isOurs) { $kept += $item }
  }
  $all = @($kept + @($newEntry))
  $Config | Add-Member -NotePropertyName "plugins" -NotePropertyValue $all -Force
}

function Get-ConfigValue {
  param($Object, [string]$Name, $Default = $null)
  if ($null -ne $Object -and $null -ne $Object.PSObject.Properties[$Name] -and $null -ne $Object.$Name) {
    return $Object.$Name
  }
  return $Default
}

function Wait-GatewayReady {
  param([int]$ProcessId, [int]$TimeoutSeconds)
  $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
  $dot = 0
  while ((Get-Date) -lt $deadline) {
    $alive = Get-Process -Id $ProcessId -ErrorAction SilentlyContinue
    if (-not $alive) { return $false }
    try {
      $resp = Invoke-RestMethod -Uri "$ControlUrl/healthz" -TimeoutSec 3
      if ($resp -and $resp.ok -eq $true) { return $true }
    } catch {
      if ($dot -eq 0 -or ((Get-Date).Second % 5) -eq 0) { Write-Host "." -NoNewline }
      $dot++
    }
    Start-Sleep -Seconds 2
  }
  return $false
}

$opencodeDir = $env:USERPROFILE + "\.config\opencode"
if ($env:OPENCODE_CONFIG_DIR) { $opencodeDir = $env:OPENCODE_CONFIG_DIR }
if (-not $OpencodeConfig) { $OpencodeConfig = Join-Path $opencodeDir "opencode.json" }

$scriptRoot = ""
if ($PSScriptRoot) { $scriptRoot = $PSScriptRoot }

$stageDir = $null
$tempRoot = $null
$useLocal = $false
if ($SourceDir) {
  $sourceExe = Join-Path $SourceDir "openvold.exe"
  $sourcePanel = Join-Path $SourceDir "panel"
  if (-not (Test-Path -LiteralPath $sourceExe) -or -not (Test-Path -LiteralPath (Join-Path $sourcePanel "package.json"))) {
    throw "В SourceDir ($SourceDir) нет openvold.exe и panel\package.json"
  }
  $useLocal = $true
} elseif ($scriptRoot -and (Test-Path -LiteralPath (Join-Path $scriptRoot "openvold.exe")) -and (Test-Path -LiteralPath (Join-Path $scriptRoot "panel\package.json"))) {
  $SourceDir = $scriptRoot
  $sourceExe = Join-Path $SourceDir "openvold.exe"
  $sourcePanel = Join-Path $SourceDir "panel"
  $useLocal = $true
}

if ($useLocal) {
  Write-Host "Устанавливаю из локальных файлов: $SourceDir"
  $stageDir = $SourceDir
} else {
  $tag = $Version
  if ($tag -and $tag -notmatch "^v") { $tag = "v$tag" }
  if ($tag) {
    $baseUrl = "https://github.com/voldcore/openvold/releases/download/$tag"
  } else {
    $baseUrl = "https://github.com/voldcore/openvold/releases/latest/download"
  }
  $zipName = "openvold_windows_amd64.zip"
  $tempRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("openvold-install-" + (New-HexString 4))
  New-Item -ItemType Directory -Force -Path $tempRoot | Out-Null
  $zipPath = Join-Path $tempRoot $zipName
  $shaPath = Join-Path $tempRoot ($zipName + ".sha256")
  Write-Host "Скачиваю $baseUrl/$zipName ..."
  Invoke-WebRequest -Uri "$baseUrl/$zipName" -OutFile $zipPath -UseBasicParsing -TimeoutSec 300
  Write-Host "Проверяю SHA-256 ..."
  try {
    Invoke-WebRequest -Uri "$baseUrl/$zipName.sha256" -OutFile $shaPath -UseBasicParsing -TimeoutSec 60
  } catch {
    throw "Не удалось скачать файл контрольной суммы $zipName.sha256: $($_.Exception.Message)"
  }
  $expected = ((Get-Content -LiteralPath $shaPath -Raw).Trim() -split "\s+")[0].ToLowerInvariant()
  $actual = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
  if (-not $expected -or $expected -ne $actual) {
    throw "SHA-256 не совпадает! ожидалось: $expected, получено: $actual"
  }
  $extractDir = Join-Path $tempRoot "extract"
  Expand-Archive -LiteralPath $zipPath -DestinationPath $extractDir -Force
  $sourceExe = Join-Path $extractDir "openvold.exe"
  $sourcePanel = Join-Path $extractDir "panel"
  if (-not (Test-Path -LiteralPath $sourceExe) -or -not (Test-Path -LiteralPath (Join-Path $sourcePanel "package.json"))) {
    throw "В архиве нет openvold.exe или panel\package.json"
  }
  $stageDir = $extractDir
}

Write-Host "Устанавливаю в $InstallDir ..."
Get-Process -Name "openvold" -ErrorAction SilentlyContinue | ForEach-Object {
  try { Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue } catch {}
}
Start-Sleep -Milliseconds 600
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
$exePath = Join-Path $InstallDir "openvold.exe"
$panelPath = Join-Path $InstallDir "panel"
$configPath = Join-Path $InstallDir "config.json"
$statePath = $configPath + ".openvold.json"
$logDir = Join-Path $InstallDir "logs"

Copy-Item -LiteralPath $sourceExe -Destination $exePath -Force
if (Test-Path -LiteralPath $panelPath) { Remove-Item -LiteralPath $panelPath -Recurse -Force }
Copy-Item -LiteralPath $sourcePanel -Destination $panelPath -Recurse -Force
New-Item -ItemType Directory -Force -Path $logDir | Out-Null

$serverKey = ""
$listen = "127.0.0.1:$ApiPort"
if (-not (Test-Path -LiteralPath $configPath)) {
  $serverKey = "ov-" + (New-HexString 20)
  $configText = [ordered]@{
    listen       = $listen
    server_keys  = @($serverKey)
    zen_keys     = @()
    go_keys      = @()
    anonymous    = $true
    keys_direct  = $false
    warp         = [ordered]@{ enabled = $true; pool_size = 3; stack = "ipv6"; proxy_fallback = $true }
    proxies      = @("direct")
    retry        = [ordered]@{ max_attempts = 3; timeout_seconds = 300 }
    models       = [ordered]@{ refresh_seconds = 300 }
    logging      = [ordered]@{ level = "info"; ring_size = 2000; file_path = "logs/openvold.log" }
    webui        = [ordered]@{ enabled = $false }
    prefer       = "zen"
  } | ConvertTo-Json -Depth 20
  Write-FileUtf8 -Path $configPath -Text $configText
  Write-Host "Создан конфиг: $configPath"
} else {
  Write-Host "Использую существующий конфиг: $configPath"
  try {
    $existingConfig = Get-Content -LiteralPath $configPath -Raw | ConvertFrom-Json
  } catch {
    throw "Не удалось разобрать существующий config.json: $($_.Exception.Message)"
  }
  $keys = @(Get-ConfigValue -Object $existingConfig -Name "server_keys" -Default @())
  if ($keys.Count -gt 0) { $serverKey = [string]$keys[0] }
  if (-not $serverKey) {
    $serverKey = "ov-" + (New-HexString 20)
    $existingConfig | Add-Member -NotePropertyName "server_keys" -NotePropertyValue @($serverKey) -Force
    Write-FileUtf8 -Path $configPath -Text ($existingConfig | ConvertTo-Json -Depth 100)
  }
  $existingListen = [string](Get-ConfigValue -Object $existingConfig -Name "listen" -Default $listen)
  if ($existingListen) { $listen = $existingListen }
  $existingWarp = Get-ConfigValue -Object $existingConfig -Name "warp" -Default $null
  if ($null -ne $existingWarp) {
    $existingPoolSize = [int](Get-ConfigValue -Object $existingWarp -Name "pool_size" -Default 0)
    if ($existingPoolSize -eq 5) {
      $existingWarp | Add-Member -NotePropertyName "pool_size" -NotePropertyValue 3 -Force
      Write-FileUtf8 -Path $configPath -Text ($existingConfig | ConvertTo-Json -Depth 100)
      Write-Host "WARP-пул обновлён до 3 горячих узлов."
    }
  }
}
$ApiBase = "http://$listen"

$controlToken = ""
$keepAutoOff = $KeepAutoOff.IsPresent
if (Test-Path -LiteralPath $statePath) {
  try {
    $state = Get-Content -LiteralPath $statePath -Raw | ConvertFrom-Json
    $controlToken = [string](Get-ConfigValue -Object $state -Name "control_token" -Default "")
  } catch {
    Write-Warning "Файл состояния $statePath повреждён, пересоздаю."
  }
}
if (-not $controlToken) {
  $controlToken = New-HexString 32
}
$autoValue = $true
if ($keepAutoOff) { $autoValue = $false }
$stateObj = [ordered]@{ auto = $autoValue; control_token = $controlToken }
Write-FileUtf8 -Path $statePath -Text ($stateObj | ConvertTo-Json -Depth 5)

Write-Host "Запускаю openvold ..."
$gatewayArgs = '-config "' + $configPath + '"'
$gw = Start-Process -FilePath $exePath -ArgumentList $gatewayArgs -WorkingDirectory $InstallDir -WindowStyle Hidden -PassThru
Write-Host "Ожидаю готовности gateway (порт $ApiPort) "
$ready = Wait-GatewayReady -ProcessId $gw.Id -TimeoutSeconds 150
if (-not $ready) {
  Write-Host ""
  $logFile = Join-Path $logDir "openvold.log"
  if (Test-Path -LiteralPath $logFile) {
    Write-Host "Последние строки лога:"
    Get-Content -LiteralPath $logFile -Tail 15 | ForEach-Object { Write-Host "  $_" }
  }
  throw "openvold не запустился. Проверьте $configPath и лог $logFile"
}
Write-Host ""
Write-Host "Gateway запущен: $ApiBase"

Write-Host "Получаю список моделей с gateway ..."
$models = Get-LiveModels -ApiBaseUrl $ApiBase -ServerKey $serverKey
Write-Host ("Моделей в списке: " + $models.Count)

$configDir = Split-Path -Parent $OpencodeConfig
if (-not (Test-Path -LiteralPath $configDir)) {
  New-Item -ItemType Directory -Force -Path $configDir | Out-Null
}
$ocText = "{}"
if (Test-Path -LiteralPath $OpencodeConfig) {
  $ocText = Get-Content -LiteralPath $OpencodeConfig -Raw
  Copy-Item -LiteralPath $OpencodeConfig -Destination ($OpencodeConfig + ".openvold.bak") -Force
}
if (-not $ocText -or -not $ocText.Trim()) { $ocText = "{}" }
try {
  $ocConfig = $ocText | ConvertFrom-Json
} catch {
  throw "Не удалось разобрать ${OpencodeConfig}: $($_.Exception.Message). Файл не изменён."
}
if ($null -eq $ocConfig) { $ocConfig = [pscustomobject]@{} }

Update-ProviderEntry -Config $ocConfig -ApiBaseUrl $ApiBase -ServerKey $serverKey -Models $models
Update-PluginEntry -Config $ocConfig -PanelPath $panelPath -ControlUrlValue $ControlUrl -Token $controlToken
$ocConfig | Add-Member -NotePropertyName "model" -NotePropertyValue "openvold/deepseek-v4.1-flash-free" -Force

$newJson = $ocConfig | ConvertTo-Json -Depth 100
$newJson | Out-Null
try {
  $null = $newJson | ConvertFrom-Json
} catch {
  throw "Внутренняя ошибка: сформирован невалидный JSON для $OpencodeConfig"
}
Write-FileUtf8 -Path $OpencodeConfig -Text $newJson
Write-Host "Обновлён $OpencodeConfig"

$runKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run"
New-Item -Path $runKey -Force | Out-Null
$runValue = '"' + $exePath + '" -config "' + $configPath + '"'
Set-ItemProperty -Path $runKey -Name "OpenVold" -Value $runValue
Write-Host "Autostart: HKCU Run -> OpenVold"

$taskName = "OpenVoldService"
$taskCommand = '"' + $exePath + '" -config "' + $configPath + '"'
$taskRegistered = $false
try {
  $schtasks = Join-Path $env:SystemRoot "System32\schtasks.exe"
  $taskArgs = @("/Create", "/TN", $taskName, "/SC", "ONLOGON", "/RL", "LIMITED", "/F", "/TR", $taskCommand)
  $taskOutput = & $schtasks @taskArgs 2>&1
  if ($LASTEXITCODE -eq 0) {
    $taskRegistered = $true
    Write-Host "Autostart: Task Scheduler -> $taskName (ONLOGON, LIMITED)"
  } else {
    Write-Warning "Task Scheduler registration failed ($LASTEXITCODE): $($taskOutput -join ' ')"
  }
} catch {
  Write-Warning "Task Scheduler registration failed: $($_.Exception.Message)"
}

try {
  $startupDir = [Environment]::GetFolderPath("Startup")
  if (-not $startupDir) { $startupDir = Join-Path $env:APPDATA "Microsoft\Windows\Start Menu\Programs\Startup" }
  New-Item -ItemType Directory -Force -Path $startupDir | Out-Null
  $shortcutPath = Join-Path $startupDir "openvold.lnk"
  $shell = New-Object -ComObject WScript.Shell
  $shortcut = $shell.CreateShortcut($shortcutPath)
  $shortcut.TargetPath = $exePath
  $shortcut.Arguments = '-config "' + $configPath + '"'
  $shortcut.WorkingDirectory = $InstallDir
  $shortcut.WindowStyle = 7
  $shortcut.Description = "openvold background service"
  $shortcut.Save()
  Write-Host "Autostart: Startup shortcut -> $shortcutPath"
} catch {
  Write-Warning "Startup shortcut creation failed: $($_.Exception.Message)"
}

if (-not $taskRegistered) {
  Write-Warning "Task Scheduler entry unavailable; Startup shortcut and HKCU Run remain active."
}
Write-Host "Добавлен автозапуск: HKCU Run -> OpenVold"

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
  } else {
    Write-Host "OpenCode Desktop сейчас не запущен; запустите его вручную."
  }
}

Write-Host ""
Write-Host "Готово! OpenVold установлен."
Write-Host "  Gateway API : $ApiBase/v1"
Write-Host "  Control API : $ControlUrl"
Write-Host "  Панель      : под полем ввода чата в OpenCode Desktop (провайдер OpenVold)"
Write-Host "  Конфиг      : $configPath"
Write-Host "  Плагин      : $panelPath"
if ($tempRoot -and (Test-Path -LiteralPath $tempRoot)) {
  try { Remove-Item -LiteralPath $tempRoot -Recurse -Force } catch {}
}
