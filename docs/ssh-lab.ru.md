# Проверка Ferry по SSH на ноутбуке, Mac mini и VPS

За один сеанс вы установите [Ferry v0.2.0](https://github.com/kulichevskiy/ferry/releases/tag/v0.2.0) без Go, подключите два Mac к Linux VPS и проверите ручной и автоматический обмен. Используйте только тестовые файлы. **На VPS будет полная читаемая копия папки и ключ владельца группы.**

| Где | Имя в Ferry | Что делает |
| --- | --- | --- |
| VPS | `vps` | Создаёт группу `ssh-test`, одобряет устройства и принимает подключения |
| Ноутбук | `laptop` | Отправляет заметку и PNG через VPS |
| Intel Mac mini | `mini` | Получает файлы и отправляет ответ через VPS |

Откройте три терминала с Bash или Zsh, по одному на каждой машине. Оставьте их открытыми до конца проверки. Выполняйте блоки по порядку. При ошибке остановитесь на этом шаге. Для постоянной установки через [Homebrew или APT](guide.ru.md#install) есть отдельная инструкция. Для этого теста используются отдельные бинарники, каталоги `FERRY_HOME` и папки с файлами. Рабочий Ferry можно оставить запущенным. Автозапуск здесь не нужен.

## 1. Проверьте SSH с каждого Mac

Вместо `ferry-vps` укажите свой SSH-псевдоним или `user@host`. Для проверки без Tailscale используйте обычный адрес VPS. Сверьте ключ хоста через консоль провайдера и убедитесь, что он уже есть в `known_hosts` на обоих Mac. Для обычной учётной записи с доступом к оболочке проверьте вход без запросов пароля.

```sh
VPS=ferry-vps
ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -T "$VPS" true && echo "SSH OK"
```

С каждого Mac нужен [SSH-доступ с пробросом TCP](guide.ru.md#ssh) к `127.0.0.1:17417` на VPS. Для учётной записи только с пробросом проверка командой `true` неприменима. Сам туннель проверит `join`. Порт SSH задайте в `~/.ssh/config`. Порт **17417** относится к Ferry и должен быть свободен на каждой машине. Открывать его в интернете и разрешать вход по SSH на Mac не нужно.

## 2. Установите тестовую копию на всех трёх машинах

Понадобятся `curl`, `unzip`, `ssh-keygen -Y verify` и `sha256sum` или `shasum`. Установщик сам выберет архив, в том числе `darwin-amd64` для Intel Mac mini. Запустите блок **один раз в каждом терминале**. Выберите домашний каталог вне синхронизируемых папок.

```sh
FERRY_LAB=$(mktemp -d "$HOME/.ferry-lab.XXXXXXXX")
(
  set -eu
  cd "${FERRY_LAB:?}"
  curl -q --proto '=https' --proto-redir '=https' -fsSL \
    https://github.com/kulichevskiy/ferry/releases/download/v0.2.0/install.sh -o install.sh
  hash=e14c4d1ee1aa252e53af81261fe75c4a60aaf57c9cbcb1bf7c5a7a07cf49642d
  if command -v sha256sum >/dev/null; then
    printf '%s  install.sh\n' "$hash" | sha256sum -c -
  else
    printf '%s  install.sh\n' "$hash" | shasum -a 256 -c -
  fi
  sh install.sh --bin "$FERRY_LAB/bin"
)
```

Дождитесь успешной проверки подписи и строки `Installed`. Затем на **всех трёх машинах** задайте переменные в тех же терминалах. Дальше `"$F"` запускает именно тестовый бинарник, `"$D"` указывает на новую пустую папку. Все переменные действуют в текущем сеансе.

```sh
unset FERRY_NETWORK
export FERRY_HOME="${FERRY_LAB:?}/state"
F="$FERRY_LAB/bin/ferry"
D="$FERRY_LAB/files"
mkdir "$D"
printf 'Test directory: %s\n' "$FERRY_LAB"
"$F" version --json
```

На всех трёх машинах ожидаются `v0.2.0` и `ferry/1`.

## 3. Создайте группу на VPS

Только на **VPS** выполните `add` и запустите приём подключений.

```sh
"$F" init --name vps --transport ssh --port 17417
"$F" identity --json
"$F" add ssh-test "$D" --json
"$F" run >"$FERRY_LAB/run.log" 2>&1 &
FERRY_PID=$!
sleep 1
"$F" doctor --json
```

Сохраните для сверки публичный `key` из `identity` и `id` группы из `"$F" status ssh-test --json`. В `doctor` проверьте `"transport":"ssh"`, `"listening":"127.0.0.1:17417"`, пустые `listener_error`, `watcher_error` и `folders`. Если процесс ещё запускается, повторите `doctor`. Поле `loopback: false` в обычном режиме SSH ожидаемо.

## 4. Подключите сначала ноутбук, затем mini

Пройдите шаги **4а–4г целиком для ноутбука**. Затем повторите их для mini. На Mac пока оставьте автоматическую синхронизацию выключенной.

### 4а. На подключаемом Mac

На ноутбуке выполните `NAME=laptop`, на mini — `NAME=mini`. Затем на выбранном Mac выполните этот блок.

```sh
"$F" init --name "${NAME:?}" --transport ssh --port 17417
"$F" identity --json
"$F" join ssh-test "$D" --owner "${VPS:?}:17417" --json
```

### 4б. Сверьте обе стороны

На Mac сравните `owner_key` из `join` с `key` самого VPS через независимый доверенный канал. Если получено `queued: true`, сначала [восстановите соединение](#queued). Сравните идентификатор `request` и публичный `key` из `identity` этого Mac с запросом на **VPS**.

```sh
"$F" requests --json
```

В `requests["ssh-test"]` должны совпасть `ID`, `Name` и `Key`. Пустое поле `Address` для SSH ожидаемо. При несовпадении остановитесь.

### 4в. На VPS одобрите проверенный запрос

Замените `REQUEST_ID` значением `request` с текущего Mac. У второй машины свой идентификатор.

```sh
"$F" approve ssh-test REQUEST_ID --read-write --json
```

### 4г. На подключаемом Mac проверьте план и выполните первый обмен

```sh
"$F" sync ssh-test --dry-run --json
"$F" status ssh-test --json
```

Если все папки пока пусты, `send`, `receive`, `backup` и `conflicts` должны быть равны нулю. Проверьте `role` (`read-write`), `id` группы и ключ владельца в `members`. При неожиданных файлах или отличающемся `id` остановитесь. Если всё совпало, выполните на этом Mac команду ниже.

```sh
"$F" sync ssh-test --require vps --timeout 30s --json
```

Ожидайте `"status":"synced"` и `vps` в `synced`. После ноутбука повторите шаг 4 на mini. Когда оба Mac подключены, переходите к передаче файлов.

## 5. Отправьте заметку и PNG с ноутбука на mini

**На ноутбуке** создайте картинку размером 1×1 и заметку со ссылкой на неё.

```sh
printf '%s' 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=' | base64 -D > "$D/pixel.png"
printf '# Laptop\n\n![pixel](pixel.png)\n' > "$D/laptop.md"
"$F" sync ssh-test --require vps --timeout 30s --json
shasum -a 256 "$D/laptop.md" "$D/pixel.png"
```

**На VPS** проверьте, что оба файла дошли.

```sh
sha256sum "$D/laptop.md" "$D/pixel.png"
```

**На mini** заберите файлы и сравните первые столбцы вывода на всех трёх машинах. Для каждого файла хеши должны совпасть.

```sh
"$F" sync ssh-test --require vps --timeout 30s --json
shasum -a 256 "$D/laptop.md" "$D/pixel.png"
```

## 6. Отправьте ответ с mini на ноутбук

**На mini** создайте вторую заметку.

```sh
printf '# Reply from mini\n' > "$D/mini.md"
"$F" sync ssh-test --require vps --timeout 30s --json
shasum -a 256 "$D/mini.md"
```

**На VPS** выполните `sha256sum "$D/mini.md"`. Затем **на ноутбуке** получите ответ и сравните его хеш с двумя другими.

```sh
"$F" sync ssh-test --require vps --timeout 30s --json
shasum -a 256 "$D/mini.md"
```

**На обоих Mac** повторите обмен без изменений. Проверьте `sent: 0`, `received: 0`, общий `id`, три устройства в `members` и отсутствие конфликтов.

```sh
"$F" sync ssh-test --require vps --timeout 30s --json
"$F" status ssh-test --json
```

**Как читать результат.** `sync` одновременно отправляет и получает изменения. `--require vps` подтверждает обмен с VPS. Доставку на второй Mac подтверждает проверка файлов на нём. Поле `inbound_only` нормально для участников без прямого маршрута. `--all` потребовал бы прямой связи со всеми. При этой схеме запуск `sync` с VPS может вернуть код 3.

## 7. Проверьте автоматическую синхронизацию

На **обоих Mac** запустите по одному процессу и проверьте `doctor`, как на VPS. На VPS продолжает работать процесс из шага 3.

```sh
"$F" run >"$FERRY_LAB/run.log" 2>&1 &
FERRY_PID=$!
sleep 1
"$F" doctor --json
```

**На VPS** создайте заметку. Дальше не запускайте `sync` вручную.

```sh
printf '# VPS automatic\n' > "$D/automatic.md"
```

Через 30–60 секунд на обоих Mac выполните `cat "$D/automatic.md"`. Оба должны показать `# VPS automatic`. Затем **на ноутбуке** создайте ещё одну заметку.

```sh
printf '# From laptop without sync\n' > "$D/auto-laptop.md"
```

Проверьте `cat "$D/auto-laptop.md"` сначала на VPS, затем на mini. Дайте mini время на очередной опрос VPS, который проходит примерно раз в 30 секунд. Проверьте `"$F" status ssh-test --json` на каждой машине. Ожидаются пять файлов, пустые `warnings`, `last_error` и `conflicts`, `pending: null` и `quarantined: 0`.

## 8. Завершите проверку

В каждом терминале сначала проверьте `ps -p "$FERRY_PID" -o command=`. Только если видите свой `$FERRY_LAB/bin/ferry run`, остановите его. Сначала остановите оба Mac, затем VPS.

```sh
kill -TERM "$FERRY_PID"
wait "$FERRY_PID"
printf 'Test directory: %s\n' "$FERRY_LAB"
```

Закройте тестовые терминалы. Каталоги останутся на диске вместе с тестовыми ключами. Если они больше не нужны, удалите только проверенные каталоги, пути к которым вы только что вывели. Для постоянной установки используйте [основную инструкцию](guide.ru.md#install).

<a id="queued"></a>
## Если запрос остался в очереди

На VPS проверьте `"$F" doctor --json`. На Mac проверьте SSH от имени того же пользователя, его `known_hosts` и доступ к `127.0.0.1:17417` через проброс. Повторно создавать группу или запускать `join` не нужно. На Mac выполните обе команды по отдельности.

```sh
"$F" sync ssh-test --dry-run --json
"$F" peers --json
```

Пока ждёте одобрения, код 5 с `awaiting approval` ожидаем. Сравните ключ VPS из `available` с `key` на VPS. Вернитесь к шагу 4б с прежним идентификатором запроса. После одобрения ещё раз сверьте ключ владельца в `members` перед обменом.
