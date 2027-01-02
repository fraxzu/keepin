<p align="center"><a href="README.md">English</a> · <a href="README.id.md">Bahasa Indonesia</a> · <a href="README.es.md">Español</a> · <strong>Русский</strong> · <a href="README.hi.md">हिन्दी</a> · <a href="README.pt-BR.md">Português (Brasil)</a> · <a href="README.zh-CN.md">简体中文</a></p>

<div align="center">

<img src="docs/images/keepin-mark.svg" alt="Keepin" width="96" height="96" />

# Keepin

### Сохраняйте видео и аудио из интернета на своём компьютере или телефоне.

Лёгкий нативный загрузчик для Windows и Android. Вставьте ссылку с YouTube, TikTok, Instagram, Facebook, X или ещё семи сайтов, выберите качество и получите файл, который воспроизводится везде. Без аккаунта, рекламы и телеметрии.

[![CI](https://github.com/fraxzu/keepin/actions/workflows/ci.yml/badge.svg)](https://github.com/fraxzu/keepin/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/fraxzu/keepin?include_prereleases&label=release)](https://github.com/fraxzu/keepin/releases)
[![Downloads](https://img.shields.io/github/downloads/fraxzu/keepin/total)](https://github.com/fraxzu/keepin/releases)
[![Go](https://img.shields.io/github/go-mod/go-version/fraxzu/keepin)](go.mod)
[![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Android-0078D4)](#download)
[![License: MIT or GPL-3.0](https://img.shields.io/badge/license-MIT%20or%20GPL--3.0-blue)](#license)

[**Загрузка**](#download) · [**Возможности**](#features) · [**Android**](#android) · [**Конфиденциальность**](#privacy) · [**Список изменений (англ.)**](CHANGELOG.md)

<br />

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/download-dark.png" />
  <img src="docs/images/download-light.png" alt="Экран загрузки Keepin в Windows" width="880" />
</picture>

</div>

> [!NOTE]
> Это краткий перевод [README на английском](README.md). При расхождениях актуальной считается английская версия.

Перед установкой прочитайте об [известных проблемах](README.md#known-issues) (англ.).

<a id="features"></a>

## Возможности

- **Двенадцать платформ:** YouTube, TikTok, Instagram, Facebook, X, Threads, Pinterest, Douyin, Bilibili, Bstation, Shopee Video и RedNote. [Подробности на английском](README.md#platforms).
- **Публикации с фото:** посты TikTok, Instagram, Douyin и RedNote сохраняются как изображения, все или только выбранные.
- **Только нужный фрагмент:** укажите начало и конец, и сохранится лишь эта часть, без перекодирования.
- **Свой плеер:** смотрите сохранённое прямо в Keepin, а многие видео ещё до сохранения.
- **Сначала посмотрите, потом сохраняйте:** для каждой ссылки показаны реально доступные варианты качества, до 4K, и размер файла.
- **Файлы, которые воспроизводятся везде:** видео с YouTube сохраняется в MP4 без перекодирования.
- **Аудио** в M4A, WebM/Opus или MP3 (в Windows для MP3 нужен необязательный компонент FFmpeg).
- **Очередь** с паузой, продолжением и повтором. Прерванная загрузка продолжается с того места, где остановилась.
- **История** с поиском и фильтром по платформам.
- **Оформление на ваш вкус:** семнадцать тем, собственный цвет и фон, в том числе из вашей картинки.
- **Сеть:** прокси (HTTP, HTTPS, SOCKS), только IPv4 или IPv6 и DNS через HTTPS.
- **Компактность и нативность:** одна программа на Go с [MyGo](https://github.com/egoist/mygo), без браузерного движка.
- Интерфейс приложения доступен на семнадцати языках, включая русский, со светлой и тёмной темами.

<a id="download"></a>

## Загрузка

Все пакеты находятся на [странице релизов](https://github.com/fraxzu/keepin/releases). В 64-разрядной Windows 10 или 11 распакуйте портативный ZIP и запустите `Keepin.exe` либо используйте установщик. При первом запуске Keepin спросит разрешение на загрузку yt-dlp. Пакеты пока не подписаны Authenticode, поэтому Windows может показать предупреждение: сначала [проверьте SHA-256](README.md#verify-your-download).

## Android

Приложению нужен Android 8 или новее и телефон ARM64. Загрузки продолжаются в фоне, ссылки можно передавать через меню «Поделиться», а файлы копировать в галерею или «Музыку» (Android 10 и новее). Чтобы установить приложение, откройте APK на телефоне и разрешите браузеру или файловому менеджеру установку приложений. Оно проверено на одном телефоне с Android 15 и, по большей части, на эмуляторе с Android 9; на Android 8 и 10–14 оно не проверялось.

## Linux (бета)

Начиная с 0.6.0 есть Keepin для Linux x64 и ARM64 с GTK 4.14 или новее, например для Ubuntu 24.04, Debian 13 или Fedora 40. Пакеты: `.deb`, `.rpm`, `PKGBUILD` для Arch и архив с `install.sh`. Keepin сообщает о новой версии, а устанавливаете её вы сами со страницы выпуска. [Как установить (на английском)](README.md#linux-beta).

<a id="privacy"></a>

## Конфиденциальность

Нет аккаунта, рекламы, аналитики и телеметрии. История и диагностика остаются на вашем устройстве. Приложение для Android находит видео TikTok через tikwm.com, поэтому этот сервис получает ссылки на TikTok, по которым вы ищете видео в приложении.

## Ответственное использование

Загружайте только те материалы, которые вы вправе сохранять, и соблюдайте условия каждой платформы.

<a id="license"></a>

## Участие и лицензия

Мы рады вашему участию: прочитайте [CONTRIBUTING.md](CONTRIBUTING.md) (англ.). Keepin распространяется по лицензии [MIT](LICENSE-MIT) **или** [GPL-3.0](LICENSE-GPL), на ваш выбор.
