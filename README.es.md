<p align="center"><a href="README.md">English</a> · <a href="README.id.md">Bahasa Indonesia</a> · <a href="README.zh-CN.md">简体中文</a> · <a href="README.hi.md">हिन्दी</a> · <strong>Español</strong> · <a href="README.pt-BR.md">Português (Brasil)</a> · <a href="README.ru.md">Русский</a></p>

<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/keepin-mark-dark.svg" />
  <img src="docs/images/keepin-mark-light.svg" alt="Keepin" width="96" height="96" />
</picture>

# Keepin

### Guarda vídeos y audio de la web en tu propio ordenador o teléfono.

Un descargador nativo y ligero para Windows y Android. Pega un enlace de YouTube, TikTok, Instagram, Facebook o X, elige la calidad y obtén un archivo que se reproduce en cualquier parte. Sin cuenta, sin anuncios, sin telemetría.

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

Keepin está en **beta pública**. Lee los [problemas conocidos](README.md#known-issues) (en inglés) antes de instalarlo.

<a id="features"></a>

## Funciones

- **Cinco plataformas:** YouTube, TikTok, Instagram, Facebook y X.
- **Mira antes de guardar:** cada enlace muestra las calidades que el vídeo ofrece de verdad, hasta 4K, con su tamaño.
- **Archivos que se reproducen en cualquier parte:** los vídeos de YouTube se guardan en MP4 sin recodificar.
- **Audio** en M4A, WebM/Opus o MP3 (en Windows, el MP3 necesita FFmpeg, que es opcional).
- **Cola** con pausa, reanudación y reintento. Una descarga interrumpida continúa desde los datos ya guardados.
- **Historial** con búsqueda y filtro por plataforma.
- **Pequeño y nativo:** un único programa en Go con [MyGo](https://github.com/egoist/mygo), sin motor de navegador.
- La aplicación está en indonesio e inglés, con tema claro y oscuro.

<a id="download"></a>

## Descarga

Todos los paquetes están en la [página de versiones](https://github.com/fraxzu/keepin/releases). En Windows 10 u 11 de 64 bits, extrae el ZIP portátil y ejecuta `Keepin.exe`, o usa el instalador. En el primer inicio, Keepin pide permiso para descargar yt-dlp. Los paquetes aún no llevan firma Authenticode, así que Windows puede mostrar un aviso: [comprueba antes el SHA-256](README.md#verify-your-download).

## Android

La aplicación necesita Android 8 o posterior en un teléfono ARM64. Las descargas siguen en segundo plano; la aplicación admite enlaces desde el menú Compartir y puede copiar los archivos a la galería (Android 10 o posterior). El APK **aún no se ha publicado**; mientras tanto se puede [compilar desde el código fuente](docs/DEVELOPMENT.md) (en inglés). Solo se ha probado en un teléfono con Android 15.

<a id="privacy"></a>

## Privacidad

Sin cuenta, anuncios, analítica ni telemetría. El historial y los diagnósticos se quedan en tu dispositivo. La aplicación de Android busca los vídeos de TikTok a través de tikwm.com, por lo que ese servicio recibe los enlaces de TikTok que consultes.

## Uso responsable

Descarga solo contenido que tengas derecho a guardar y respeta las condiciones de cada plataforma.

<a id="license"></a>

## Contribuir y licencia

Las contribuciones son bienvenidas: lee [CONTRIBUTING.md](CONTRIBUTING.md) (en inglés). Keepin tiene licencia [MIT](LICENSE-MIT) **o** [GPL-3.0](LICENSE-GPL), a tu elección.
