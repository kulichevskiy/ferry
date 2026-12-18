# Ferry

Ferry синхронизирует папки между компьютерами по Tailscale или SSH. На каждой машине хранится своя копия. Можно работать офлайн. Когда связь восстановится, компьютеры обменяются изменениями.

Например, вы сохраняете в Obsidian на ноутбуке фото доски после встречи. Агент на Mac mini составляет по снимку список задач в Markdown. Список появляется на ноутбуке без плагинов и облачного диска.

Начните с компьютера, который будет управлять доступом. Через SSH с него можно установить Ferry и на сервер.

## Установка без Go

**Homebrew** на Mac

```sh
brew install kulichevskiy/tap/ferry
```

**Debian 12+ и Ubuntu 22.04+** с `curl`. Первая команда добавляет [подписанный источник APT](docs/guide.ru.md#apt).

```sh
sudo curl -fsSL https://kulichevskiy.github.io/ferry/ferry.sources -o /etc/apt/sources.list.d/ferry.sources && sudo apt update && sudo apt install ferry
```

## Соедините два компьютера

```sh
ferry
```

1. Выберите папку, **Start a new sync** и **Connect a device**.
2. Выберите SSH-сервер или введите `user@host`. Сверьте ключи и проверьте пути. Подтвердите установку и план обмена.
3. Выберите **Test synchronization**, чтобы проверить оба направления. Повторный запуск `ferry` откроет панель управления.

Состояние покажет `ferry status`, справку — `ferry --help`. [Пошаговая настройка](docs/guide.ru.md#wizard) · [Два Mac и VPS](docs/ssh-lab.ru.md) · [Другие способы установки](docs/guide.ru.md#install)

## Как попросить агента всё настроить

```text
Настрой Ferry по https://github.com/kulichevskiy/ferry/blob/main/docs/agent-setup.md.
Уточни у меня компьютеры, папки и владельца группы. Сверь ключи и проверь
резервные копии. Покажи план первого обмена и дождись моего согласия.
Проверь передачу заметки и картинки в обе стороны. Покажи, как проверить синхронизацию.
```

Ferry пока в разработке. Если удалить файл на одной машине, он исчезнет и на другой. Начните с пустых папок и храните резервную копию заметок отдельно.

[Ручная настройка](docs/guide.ru.md) · [Инструкция для агента](docs/agent-setup.md) · [Безопасность](SECURITY.md) · [Удаление через `ferry uninstall`](docs/guide.ru.md#uninstall) · [Лицензия MIT](LICENSE) · [English](README.md)
