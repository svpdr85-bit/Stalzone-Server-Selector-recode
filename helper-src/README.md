![Главное меню STALZONE Tunnel Switcher](docs/assets/screenshot.png)

[![eng](https://img.shields.io/badge/lang-English-blue)](README.en.md)
[![ru](https://img.shields.io/badge/lang-Russian-blue)](README.md)
[![Downloads](https://img.shields.io/github/downloads/SilentBless/stalzone-tunnel-switcher/total?label=Downloads&color=green)](https://github.com/SilentBless/stalzone-tunnel-switcher/releases)
[![Latest Release](https://img.shields.io/github/v/release/SilentBless/stalzone-tunnel-switcher?label=Latest)](https://github.com/SilentBless/stalzone-tunnel-switcher/releases/latest)

## Установка

Нужна Windows 10 или 11 (x64).

1. Скачайте `tunnel-switcher.zip` из [последнего релиза](https://github.com/SilentBless/stalzone-tunnel-switcher/releases/latest).
2. Распакуйте архив целиком.
3. Запустите `cli.exe`.
4. Выберите **Установить** и подтвердите запрос Windows на права администратора (UAC).

При обновлении распакуйте новую версию и снова выберите **Установить**, чтобы обновить программу, которая запускает игру.

## Выбор туннеля

1. Откройте **Выбрать туннель**.
2. Выберите игровой регион, затем группу туннелей и нужный узел.
3. Если игра открыта, перезапустите её.

Чтобы вернуть выбор игры, выберите **Выбор игры** в том же регионе. Если для него включён поиск при запуске, выключите и его. Изменение вступит в силу при следующем запуске игры.

## Туннель при запуске

В главном меню откройте **Туннель при запуске** и выберите регион. При каждом запуске программа заново проверит туннели по вашему критерию, пропуская исключённые группы.

Поиск занимает до 15 секунд. Если ни один узел не подойдёт, туннель выберет игра. Выключите режим, чтобы вернуться к сохранённому ручному выбору.

## Список туннелей

Выберите **Экспорт туннелей** в главном меню, чтобы сохранить список в `tunnels.txt`. Если часть регионов недоступна, программа покажет, каких регионов нет в файле.

## Удаление

Откройте `cli.exe` и выберите **Удалить**. Подтвердите запрос Windows (UAC). После успешного удаления можно стереть папку.

## Лицензия

[MIT](LICENSE)
