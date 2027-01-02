<p align="center"><a href="README.md">English</a> · <a href="README.id.md">Bahasa Indonesia</a> · <strong>Español</strong> · <a href="README.ru.md">Русский</a> · <a href="README.hi.md">हिन्दी</a> · <a href="README.pt-BR.md">Português (Brasil)</a> · <a href="README.zh-CN.md">简体中文</a></p>

<div align="center">

<img src="docs/images/keepin-mark.svg" alt="Keepin" width="96" height="96" />

# Keepin

### Guarda vídeos y audio de la web en tu propio ordenador o teléfono.

Un descargador nativo y ligero para Windows y Android. Pega un enlace de YouTube, TikTok, Instagram, Facebook, X o siete sitios más, elige la calidad y obtén un archivo que se reproduce en cualquier parte. Sin cuenta, sin anuncios, sin telemetría.

[![CI](https://github.com/fraxzu/keepin/actions/workflows/ci.yml/badge.svg)](https://github.com/fraxzu/keepin/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/fraxzu/keepin?include_prereleases&label=release)](https://github.com/fraxzu/keepin/releases)
[![Downloads](https://img.shields.io/github/downloads/fraxzu/keepin/total)](https://github.com/fraxzu/keepin/releases)
[![Go](https://img.shields.io/github/go-mod/go-version/fraxzu/keepin)](go.mod)
[![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Android-0078D4)](#download)
[![License: MIT or GPL-3.0](https://img.shields.io/badge/license-MIT%20or%20GPL--3.0-blue)](#license)

[**Descarga**](#download) · [**Funciones**](#features) · [**Android**](#android) · [**Privacidad**](#privacy) · [**Registro de cambios (inglés)**](CHANGELOG.md)

<br />

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/download-dark.png" />
  <img src="docs/images/download-light.png" alt="Pantalla de descarga de Keepin en Windows" width="880" />
</picture>

</div>

> [!NOTE]
> Esta es una traducción resumida del [README en inglés](README.md). Si hay diferencias, la versión inglesa es la más reciente.

Lee los [problemas conocidos](README.md#known-issues) (en inglés) antes de instalarlo.

<a id="features"></a>

## Funciones

- **Doce plataformas:** YouTube, TikTok, Instagram, Facebook, X, Threads, Pinterest, Douyin, Bilibili, Bstation, Shopee Video y RedNote. [Detalles, en inglés](README.md#platforms).
- **Publicaciones de fotos:** las de TikTok, Instagram, Douyin y RedNote se guardan como imágenes, todas o solo las que elijas.
- **Solo la parte que quieras:** indica el inicio y el final, y se guarda esa parte sin recodificar.
- **Reproductor propio:** mira lo que guardaste dentro de Keepin y muchos vídeos antes de guardarlos.
- **Mira antes de guardar:** cada enlace muestra las calidades que el vídeo ofrece de verdad, hasta 4K, con su tamaño.
- **Archivos que se reproducen en cualquier parte:** los vídeos de YouTube se guardan en MP4 sin recodificar.
- **Audio** en M4A, WebM/Opus o MP3 (en Windows, el MP3 necesita FFmpeg, que es opcional).
- **Cola** con pausa, reanudación y reintento. Una descarga interrumpida continúa desde los datos ya guardados.
- **Historial** con búsqueda y filtro por plataforma.
- **A tu gusto:** diecisiete temas, un color propio y un fondo, también con una imagen tuya.
- **Red:** proxy (HTTP, HTTPS, SOCKS), solo IPv4 o IPv6, y DNS sobre HTTPS.
- **Pequeño y nativo:** un único programa en Go con [MyGo](https://github.com/egoist/mygo), sin motor de navegador.
- La aplicación está en diecisiete idiomas, entre ellos español, con tema claro y oscuro.

<a id="download"></a>

## Descarga

Todos los paquetes están en la [página de versiones](https://github.com/fraxzu/keepin/releases). En Windows 10 u 11 de 64 bits, extrae el ZIP portátil y ejecuta `Keepin.exe`, o usa el instalador. En el primer inicio, Keepin pide permiso para descargar yt-dlp. Los paquetes aún no llevan firma Authenticode, así que Windows puede mostrar un aviso: [comprueba antes el SHA-256](README.md#verify-your-download).

## Android

La aplicación necesita Android 8 o posterior en un teléfono ARM64. Las descargas siguen en segundo plano; la aplicación admite enlaces desde el menú Compartir y puede copiar los archivos a la galería o a Música (Android 10 o posterior). Para instalarla, abre el APK en el teléfono y permite que el navegador o el gestor de archivos instale aplicaciones. Se ha probado en un teléfono con Android 15 y, en su mayor parte, en un emulador con Android 9; Android 8 y del 10 al 14 no se han probado.

## Linux (beta)

Desde la 0.6.0 hay Keepin para Linux x64 y ARM64 con GTK 4.14 o posterior, como Ubuntu 24.04, Debian 13 o Fedora 40. Se distribuye como `.deb`, `.rpm`, `PKGBUILD` para Arch y un archivo con `install.sh`. Keepin avisa cuando hay una versión nueva y tú la instalas desde la página de la versión. [Cómo instalarlo (en inglés)](README.md#linux-beta).

<a id="privacy"></a>

## Privacidad

Sin cuenta, anuncios, analítica ni telemetría. El historial y los diagnósticos se quedan en tu dispositivo. La aplicación de Android busca los vídeos de TikTok a través de tikwm.com, por lo que ese servicio recibe los enlaces de TikTok que consultes.

## Uso responsable

Descarga solo contenido que tengas derecho a guardar y respeta las condiciones de cada plataforma.

<a id="license"></a>

## Contribuir y licencia

Las contribuciones son bienvenidas: lee [CONTRIBUTING.md](CONTRIBUTING.md) (en inglés). Keepin tiene licencia [MIT](LICENSE-MIT) **o** [GPL-3.0](LICENSE-GPL), a tu elección.
