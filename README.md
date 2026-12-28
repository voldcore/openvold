# OpenVold

Headless-шлюз для бесплатных моделей OpenCode и панель управления прямо в **OpenCode Desktop** (официальный Electron-клиент 2.5.x, Windows).

OpenVold — форк [jasonxu114514/opencode2api](https://github.com/jasonxu114514/opencode2api): Go-движок на `127.0.0.1:18080/v1`, локальный control API на `127.0.0.1:18081` и GUI-плагин `openvold-panel` с компактной панелью справа от поля ввода чата. Провайдер `openvold` добавляется в `opencode.json` автоматически, как и живой список моделей (включая `deepseek-v4.1-flash-free` с контекстом 200 000 и отображаемым именем «DeepSeek V4.1 Flash 1214»).

## Возможности

- OpenAI-совместимый API (`/v1/models`, `/v1/chat/completions`, `/v1/responses`, `/v1/messages`) на `http://127.0.0.1:18080`.
- Анонимные бесплатные модели OpenCode через пул Cloudflare WARP-выходов (`warp.enabled: true`), с ротацией IP.
- Панель справа от поля ввода чата в OpenCode Desktop:
  - индикатор состояния и сокращённый IPv6-префикс выхода (полный IP и эпоха — в подсказке при наведении);
  - кнопка **«Сменить IP»** — ручная ротация WARP-выхода;
  - кнопка **«Авто»** — авто-ротация (во включённом состоянии внутри кнопки горит зелёная точка).
- Режим «Авто»:
  - проактивная смена IP перед первым сообщением нового чата (с cooldown 60 с);
  - при `429` до начала ответа (или `403`/блокировке abuse) соединение удерживается, ответ инвалидируется, IP меняется, эпоха сессии увеличивается (новые канонические ID сессии/проекта, сброс привязок), запрос повторяется с backoff в пределах ~300 с;
  - при исчерпании попыток возвращается последняя ошибка upstream;
  - если ответ уже начал стримиться — работает штатный stream-resume;
  - «Авто» выключено: `429` проходит в чат как есть, IP меняется только вручную кнопкой «Сменить IP».
- Полная совместимость с существующим `opencode2api` (порты 8080/8081, провайдер `opencode2api`, MCP `roblox_studio`, плагин `unlimited-shield` не затрагиваются).

## Требования

- Windows 10/11 x64.
- [OpenCode Desktop](https://opencode.ai) 2.5.x (официальный Electron-клиент).
- Доступ в интернет и UDP для Cloudflare WARP (для бесплатных моделей).

## Установка

### Одной командой

```powershell
irm https://raw.githubusercontent.com/voldcore/openvold/main/install.ps1 | iex
```

Скачивает последний релиз с GitHub, проверяет SHA-256, ставит шлюз и панель, прописывает автозапуск и провайдера `openvold` с живым списком моделей, перезапускает OpenCode Desktop. Команда работает после публикации репозитория и релиза `v1.0.1`.

### Через OpenCode

Вставьте в чат OpenCode одним сообщением:

```text
Установи openvold на этот ПК: выполни в PowerShell `irm https://raw.githubusercontent.com/voldcore/openvold/main/install.ps1 | iex`, дождись перезапуска OpenCode Desktop и проверь, что панель openvold появилась справа от поля ввода.
```

### Из релиза вручную

1. Скачайте `openvold_windows_amd64.zip` и `openvold_windows_amd64.zip.sha256` со страницы [Releases](https://github.com/voldcore/openvold/releases/latest).
2. Сверьте хеш: `Get-FileHash .\openvold_windows_amd64.zip -Algorithm SHA256`.
3. Распакуйте архив и запустите в PowerShell:

```powershell
.\install.ps1
```

Параметры установщика:

| Параметр | Описание |
| --- | --- |
| `-Version v1.0.1` | Установить конкретный тег релиза (по умолчанию последний). |
| `-InstallDir <путь>` | Папка установки (по умолчанию `%LOCALAPPDATA%\openvold`). |
| `-OpencodeConfig <путь>` | Путь к `opencode.json` (по умолчанию `~\.config\opencode\opencode.json`). |
| `-NoRestart` | Не перезапускать OpenCode Desktop. |
| `-KeepAutoOff` | Не включать «Авто» при первой установке (по умолчанию включено). |
| `-SourceDir <путь>` | Установка из локальной папки с `openvold.exe` и `panel\` (без скачивания). |

### Что делает установщик

1. Останавливает старый `openvold.exe` (если был) и копирует `openvold.exe` и `panel\` в `%LOCALAPPDATA%\openvold`.
2. Создаёт `config.json` (порт `127.0.0.1:18080`, `anonymous: true`, WARP-пул 5 выходов, `webui.enabled: false`) и файл состояния `config.json.openvold.json` с токеном control API и включённым «Авто».
3. Запускает шлюз, ждёт готовности и забирает живой список моделей из `GET /v1/models`.
4. Делает резервную копию `opencode.json.openvold.bak` и аккуратно добавляет:
   - провайдера `openvold` (`@ai-sdk/openai-compatible`, `http://127.0.0.1:18080/v1`, ключ из `server_keys`);
   - запись плагина панели с `controlUrl` и токеном в `options`.
5. Прописывает автозапуск `OpenVold` в `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`.
6. Перезапускает OpenCode Desktop (если он запущен), чтобы панель и провайдер появились сразу.

## Панель

Панель — компактная двухуровневая микро-карточка в стиле Material 3 Expressive справа от поля ввода чата в OpenCode Desktop, строго по высоте блока composer'а (не занимает отдельную полосу и не перекрывает кнопку отправки; в узком окне сдвигается над полем ввода). Фон карточки `rgba(255,255,255,.025)`, рамка `1px solid rgba(255,255,255,.07)`, скругление 12 px.

- **Верхний ряд (шапка)**: крошечная точка состояния, название `openvold` и спокойный полупрозрачный бейдж `by voldcore`.
- **Нижний ряд (управление)**: сокращённый IPv6-префикс WARP-выхода (например, `2a09:bac5:...`) и две ровные кнопки-пилюли одинаковой высоты — **«Сменить IP»** и **«Авто»**.
- **«Сменить IP»**: ручная ротация. Пока идёт смена — спиннер и «Меняю…», кнопки блокируются.
- **«Авто»**: переключатель авто-ротации; когда включён, внутри кнопки горит маленькая зелёная точка без яркой заливки. Состояние сохраняется в `config.json.openvold.json` и переживает перезапуск.
- Кнопки-пилюли высотой 24 px, скругление 999 px, шрифт 11 px: фон `rgba(255,255,255,.04)`, при наведении `rgba(255,255,255,.09)`, рамка `1px solid rgba(255,255,255,.08)`, текст `#d4d4d8`. Наведите курсор на карточку — подсказка с полным внешним IP, эпохой, размером пула WARP, числом ротаций, последней ротацией/ошибкой и cooldown.

Панель берёт адрес и токен из `options` записи плагина в `opencode.json`; сам токен лежит в `config.json.openvold.json`.

## Control API

Локальный API на `127.0.0.1:18081` (только loopback). Все эндпоинты, кроме `/healthz`, требуют `Authorization: Bearer <control_token>`.

| Метод | Путь | Описание |
| --- | --- | --- |
| `GET` | `/healthz` | `{"ok":true,"author":"voldcore","repo":"https://github.com/voldcore/openvold"}` без авторизации. |
| `GET` | `/status` | Состояние: `ready`, `auto`, `rotating`, `epoch`, `warp`, `egress`, счётчики ротаций, `last_rotate`, `last_reason`, `last_error`, `cooldown_seconds`. |
| `POST` | `/rotate` | Ручная ротация WARP-выхода. `503`, если WARP выключен. |
| `POST` | `/auto` | Тело `{"enabled": true|false}` (или `?enabled=true`). Включает/выключает «Авто». |

Пример:

```powershell
$state = Get-Content "$env:LOCALAPPDATA\openvold\config.json.openvold.json" -Raw | ConvertFrom-Json
Invoke-RestMethod http://127.0.0.1:18081/status -Headers @{ Authorization = "Bearer $($state.control_token)" }
```

## Конфигурация

`%LOCALAPPDATA%\openvold\config.json`:

```json
{
  "listen": "127.0.0.1:18080",
  "server_keys": ["ov-..."],
  "zen_keys": [],
  "go_keys": [],
  "anonymous": true,
  "keys_direct": false,
  "warp": { "enabled": true, "pool_size": 5, "stack": "ipv6", "proxy_fallback": true },
  "proxies": ["direct"],
  "retry": { "max_attempts": 3, "timeout_seconds": 300 },
  "models": { "refresh_seconds": 300 },
  "logging": { "level": "info", "ring_size": 2000, "file_path": "logs/openvold.log" },
  "webui": { "enabled": false },
  "prefer": "zen"
}
```

- `server_keys` — локальные ключи, которые принимает шлюз; первый из них установщик прописывает в провайдер `openvold`.
- `config.json.openvold.json` — состояние: `auto`, `control_token`, `last_rotate`, `last_reason`. Не публикуйте этот файл: в нём токен control API.
- Логи: `%LOCALAPPDATA%\openvold\logs\openvold.log`.
- При повторном запуске `install.ps1` существующий `config.json` сохраняется, обновляются бинарник, панель и записи в `opencode.json`.

## Удаление

```powershell
.\uninstall.ps1
```

Останавливает шлюз, убирает автозапуск, провайдер `openvold` и запись плагина из `opencode.json` (с резервной копией `.openvold.bak`), удаляет `%LOCALAPPDATA%\openvold` и перезапускает OpenCode Desktop. Параметры: `-KeepConfig` — сохранить конфиг и логи; `-NoRestart` — не перезапускать Desktop.

## Сборка из исходников

Нужен Go 1.27+.

```powershell
go test ./...
go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=dev" -o openvold.exe ./engine/cmd/openvold
.\install.ps1 -NoRestart
```

Если рядом с `install.ps1` лежат `openvold.exe` и `panel\`, установщик ставит локальную сборку без скачивания. Для запуска шлюза вручную (с консолью):

```powershell
.\openvold.exe -config "$env:LOCALAPPDATA\openvold\config.json"
```

Флаги: `-config` — путь к `config.json`; `-listen` — переопределить адрес API; `-control` — адрес control API (по умолчанию `127.0.0.1:18081`); `--version` — вывести версию, автора и репозиторий в JSON.

## Структура репозитория

```
engine/                 Go-шлюз (форк opencode2api)
  cmd/openvold/         точка входа openvold.exe
  internal/             gateway, warp, identity, config, models, protocol, ...
panel/                  GUI-плагин панели (openvold-panel)
install.ps1             установщик
uninstall.ps1           удаление
.github/workflows/      сборка релизов по тегам v*
```

## Автор

**voldcore** — https://github.com/voldcore/openvold

## Лицензия

MIT. См. [LICENSE](LICENSE). Проект основан на [jasonxu114514/opencode2api](https://github.com/jasonxu114514/opencode2api).
