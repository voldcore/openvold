# OpenVold

Headless-шлюз для бесплатных моделей OpenCode и панель управления прямо в **OpenCode Desktop** (официальный Electron-клиент 2.5.x, Windows).

OpenVold — Go-движок на `127.0.0.1:18080/v1`, локальный control API на `127.0.0.1:18081` и GUI-плагин `openvold-panel` с компактной панелью справа от поля ввода чата. Провайдер `openvold` добавляется в `opencode.json` автоматически, как и живой список моделей (включая `deepseek-v4.1-flash-free` с контекстом 200 000 и отображаемым именем «DeepSeek V4.1 Flash 1214»).

## Возможности

- OpenAI-совместимый API (`/v1/models`, `/v1/chat/completions`, `/v1/responses`, `/v1/messages`) на `http://127.0.0.1:18080`.
- Анонимные бесплатные модели OpenCode через пул Cloudflare WARP-выходов (`warp.enabled: true`), с ротацией IP.
- Панель справа от поля ввода чата в OpenCode Desktop:
  - индикатор состояния и сокращённый IPv6-префикс выхода (полный IP и эпоха — в подсказке при наведении);
  - кнопка **«Сменить IP»** — ручная ротация WARP-выхода;
  - кнопка **«Авто»** — авто-ротация (во включённом состоянии внутри кнопки горит зелёная точка);
  - клик по названию `openvold` открывает локальный веб-дашборд в браузере.
- Встроенный веб-дашборд на `http://127.0.0.1:18081/`: токены и запросы за сегодня и за всё время, счётчик спасённых от `429` запросов, средний TTFT, живая лента последних 50 запросов, узлы WARP-пула с ping/TTFB, кнопки «Сменить IP», «Авто» и «Сбросить статистику». Статистика хранится в `%LOCALAPPDATA%\openvold\stats.json`.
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

Скачивает последний релиз с GitHub, проверяет SHA-256, ставит шлюз и панель, прописывает автозапуск и провайдера `openvold` с живым списком моделей, перезапускает OpenCode Desktop. Команда работает после публикации репозитория и релиза `v1.1.1`.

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
| `-Version v1.1.1` | Установить конкретный тег релиза (по умолчанию последний). |
| `-InstallDir <путь>` | Папка установки (по умолчанию `%LOCALAPPDATA%\openvold`). |
| `-OpencodeConfig <путь>` | Путь к `opencode.json` (по умолчанию `~\.config\opencode\opencode.json`). |
| `-NoRestart` | Не перезапускать OpenCode Desktop. |
| `-KeepAutoOff` | Не включать «Авто» при первой установке (по умолчанию включено). |
| `-SourceDir <путь>` | Установка из локальной папки с `openvold.exe` и `panel\` (без скачивания). |

### Что делает установщик

1. Останавливает старый `openvold.exe` (если был) и копирует `openvold.exe` и `panel\` в `%LOCALAPPDATA%\openvold`.
2. Создаёт `config.json` (порт `127.0.0.1:18080`, `anonymous: true`, WARP-пул 3 выходов, `webui.enabled: false`) и файл состояния `config.json.openvold.json` с токеном control API и включённым «Авто».
3. Запускает шлюз, ждёт готовности и забирает живой список моделей из `GET /v1/models`.
4. Делает резервную копию `opencode.json.openvold.bak` и аккуратно добавляет:
   - провайдера `openvold` (`@ai-sdk/openai-compatible`, `http://127.0.0.1:18080/v1`, ключ из `server_keys`);
   - запись плагина панели с `controlUrl` и токеном в `options`.
5. Прописывает автозапуск `OpenVold` в `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`.
6. Перезапускает OpenCode Desktop (если он запущен), чтобы панель и провайдер появились сразу.

## Панель

Панель — компактная двухуровневая микро-карточка в стиле Material 3 Expressive справа от поля ввода чата в OpenCode Desktop, строго по высоте блока composer'а (не занимает отдельную полосу и не перекрывает кнопку отправки; в узком окне сдвигается над полем ввода). Фон карточки `rgba(255,255,255,.025)`, рамка `1px solid rgba(255,255,255,.07)`, скругление 12 px.

- **Верхний ряд (шапка)**: крошечная точка состояния, название `openvold` и спокойный полупрозрачный бейдж `by voldcore`. Клик по шапке (или `Enter`/`Space` с клавиатуры) открывает встроенный дашборд `http://127.0.0.1:18081/` в браузере по умолчанию.
- **Нижний ряд (управление)**: сокращённый IPv6-префикс WARP-выхода (например, `2a09:bac5:...`) и две ровные кнопки-пилюли одинаковой высоты — **«Сменить IP»** и **«Авто»**.
- **«Сменить IP»**: ручная ротация. Пока идёт смена — спиннер и «Меняю…», кнопки блокируются.
- **«Авто»**: переключатель авто-ротации; когда включён, внутри кнопки горит маленькая зелёная точка без яркой заливки. Состояние сохраняется в `config.json.openvold.json` и переживает перезапуск.
- Кнопки-пилюли высотой 24 px, скругление 999 px, шрифт 11 px: фон `rgba(255,255,255,.04)`, при наведении `rgba(255,255,255,.09)`, рамка `1px solid rgba(255,255,255,.08)`, текст `#d4d4d8`. Наведите курсор на карточку — подсказка с полным внешним IP, эпохой, размером пула WARP, числом ротаций, последней ротацией/ошибкой и cooldown.

Панель берёт адрес и токен из `options` записи плагина в `opencode.json`; сам токен лежит в `config.json.openvold.json`.

## Дашборд

Веб-интерфейс встроен в `openvold.exe` (`go:embed`) и открывается на том же loopback-адресе control API: **http://127.0.0.1:18081/**. Стиль Material 3 Expressive в палитре voldcore (графит `#0B0D10`, лайм `#D9FF00`, оранжевый `#FF4D1D`), без внешних CDN и шрифтов; страница собирается из локальных ассетов.

- **Карточки метрик**: токены за сегодня и за всё время (вход / выход / всего), общее число запросов и ошибок, количество запросов, спасённых от `429` сменой IP без обрыва стрима, средний TTFT (мс) по успешным ответам.
- **Живая лента**: последние 50 запросов (время, модель, IPv6 `/64` egress, токены, задержка и TTFT в подсказке, бейдж `200 OK` / `429 -> Смена IP` / `ERROR`). Обновляется каждые 1,5 секунды через `GET /api/stats`.
- **Egress**: активный IPv6-префикс, кнопка **«Сменить IP»**, переключатель **«Авто»**, кнопка **«Сбросить статистику»** с подтверждением.
- **WARP-пул**: 3 горячих узла (1 в работе + 2 резервных для мгновенного переключения при `429`), ping (время установки соединения) и медианный TTFB. При `429` или сбое узел сразу удаляется из пула без 70-минутного остывания, а в фоне регистрируется новый WARP-профиль с новым ключом и IPv6-префиксом на замену. Регистрации троттлятся: не чаще одной в 3 секунды, при `429` на самой регистрации — пауза 15 секунд.
- **Хранение**: статистика пишется атомарно в `%LOCALAPPDATA%\openvold\stats.json` (`version`, `today_date`, `today`, `all_time`, `feed`) и переживает перезапуск; «сегодня» сбрасывается при смене локальной даты, `all_time` и лента сохраняются. Файл не содержит ключей и токенов.
- **Безопасность**: `/`, `/assets/*` и `/api/*` отдаются только с loopback и не имеют permissive CORS; мутации `/api/rotate`, `/api/auto`, `/api/stats/reset` принимают только `POST` и отклоняют cross-origin запросы (`403`). Существующие `/status`, `/rotate`, `/auto` по-прежнему требуют bearer-токен.

## Control API

Локальный API на `127.0.0.1:18081` (только loopback). Эндпоинты панели `/status`, `/rotate`, `/auto` требуют `Authorization: Bearer <control_token>`; `/healthz`, страница дашборда и `/api/*` работают без токена (дашборд — same-origin, API защищён проверкой источника).

| Метод | Путь | Описание |
| --- | --- | --- |
| `GET` | `/healthz` | `{"ok":true,"author":"voldcore","repo":"https://github.com/voldcore/openvold"}` без авторизации. |
| `GET` | `/` | Встроенный веб-дашборд. |
| `GET` | `/api/stats` | Снимок дашборда: `today`, `all_time`, `feed` (последние 50, новые первыми), `warp` с узлами пула, состояние авто-ротации и версия. |
| `POST` | `/api/rotate` | Ручная ротация WARP-выхода из дашборда. `503`, если WARP выключен. |
| `POST` | `/api/auto` | Тело `{"enabled": true|false}`. Переключает «Авто». |
| `POST` | `/api/stats/reset` | Обнуляет статистику и ленту; настройки WARP и авто-ротации сохраняются. |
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
  "warp": { "enabled": true, "pool_size": 3, "stack": "ipv6", "proxy_fallback": true },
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
- `stats.json` — накопленная статистика дашборда (токены, запросы, спасённые 429, TTFT, последние 50 запросов). Можно удалить при остановленном шлюзе, чтобы начать с нуля.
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
engine/                 Go-шлюз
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

MIT. См. [LICENSE](LICENSE).
