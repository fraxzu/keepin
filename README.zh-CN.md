<p align="center"><a href="README.md">English</a> · <a href="README.id.md">Bahasa Indonesia</a> · <a href="README.es.md">Español</a> · <a href="README.ru.md">Русский</a> · <a href="README.hi.md">हिन्दी</a> · <a href="README.pt-BR.md">Português (Brasil)</a> · <strong>简体中文</strong></p>

<div align="center">

<img src="docs/images/keepin-mark.svg" alt="Keepin" width="96" height="96" />

# Keepin

### 把网络上的视频和音频保存到自己的电脑或手机。

适用于 Windows 和 Android 的轻量原生下载工具。粘贴 YouTube、TikTok、Instagram、Facebook、X 或另外七个网站的链接，选择画质，即可得到随处都能播放的文件。无需账号，没有广告，没有遥测。

[![CI](https://github.com/fraxzu/keepin/actions/workflows/ci.yml/badge.svg)](https://github.com/fraxzu/keepin/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/fraxzu/keepin?include_prereleases&label=release)](https://github.com/fraxzu/keepin/releases)
[![Downloads](https://img.shields.io/github/downloads/fraxzu/keepin/total)](https://github.com/fraxzu/keepin/releases)
[![Go](https://img.shields.io/github/go-mod/go-version/fraxzu/keepin)](go.mod)
[![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Android-0078D4)](#download)
[![License: MIT or GPL-3.0](https://img.shields.io/badge/license-MIT%20or%20GPL--3.0-blue)](#license)

[**下载**](#download) · [**功能**](#features) · [**Android**](#android) · [**隐私**](#privacy) · [**更新日志（英文）**](CHANGELOG.md)

<br />

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/download-dark.png" />
  <img src="docs/images/download-light.png" alt="Windows 版 Keepin 的下载页面" width="880" />
</picture>

</div>

> [!NOTE]
> 本文是[英文 README](README.md) 的简要翻译。如有出入，以英文版为准。

安装前请阅读[已知问题](README.md#known-issues)（英文）。

<a id="features"></a>

## 功能

- **十二个平台：** YouTube、TikTok、Instagram、Facebook、X、Threads、Pinterest、抖音、哔哩哔哩、Bstation、Shopee Video 和小红书。[详情（英文）](README.md#platforms)。
- **图文作品：** TikTok、Instagram、抖音和小红书的图片作品保存为图片，可全部保存，也可只选其中几张。
- **只保存需要的片段：** 填写开始和结束时间，即可保存该片段，不重新编码。
- **自带播放器：** 在 Keepin 内观看已保存的视频，许多视频在保存前也能观看。
- **先看再存：** 每个链接都会显示视频实际提供的画质（最高 4K）和文件大小。
- **随处可播的文件：** YouTube 视频保存为 MP4，不重新编码。
- **音频**可保存为 M4A、WebM/Opus 或 MP3（在 Windows 上，MP3 需要可选组件 FFmpeg）。
- **下载队列**支持暂停、继续和重试。中断的下载会从已保存的数据继续。
- **历史记录**支持搜索和按平台筛选。
- **外观随心：** 十七种主题、自定义颜色和背景，也可使用自己的图片。
- **网络：** 代理（HTTP、HTTPS、SOCKS）、仅 IPv4 或仅 IPv6，以及 DNS over HTTPS。
- **小巧原生：** 使用 [MyGo](https://github.com/egoist/mygo) 构建的单个 Go 程序，不含浏览器引擎。
- 应用界面提供包括简体中文在内的十七种语言，以及浅色和深色主题。

<a id="download"></a>

## 下载

所有安装包都在[发布页面](https://github.com/fraxzu/keepin/releases)。在 64 位 Windows 10 或 11 上，可解压便携版 ZIP 并运行 `Keepin.exe`，也可使用安装程序。首次启动时，Keepin 会在征得你同意后下载 yt-dlp。安装包尚未进行 Authenticode 签名，Windows 可能会发出警告：请先[核对 SHA-256](README.md#verify-your-download)。

## Android

Android 应用需要 Android 8 或更高版本以及 ARM64 手机。下载可在后台进行，可通过“分享”菜单接收链接，并可将文件复制到图库或音乐（Android 10 及以上）。安装时，在手机上打开 APK，并允许浏览器或文件管理器安装应用。已在一部 Android 15 手机上测试，并在 Android 9 模拟器上测试了大部分功能；Android 8 以及 10 至 14 尚未测试。

## Linux（测试版）

从 0.6.0 起，Keepin 支持 GTK 4.14 或更高版本的 Linux x64 与 ARM64，例如 Ubuntu 24.04、Debian 13 或 Fedora 40。提供 `.deb`、`.rpm`、适用于 Arch 的 `PKGBUILD`，以及附带 `install.sh` 的压缩包。有新版本时 Keepin 会提醒，由你从版本页面自行安装。[安装方法（英文）](README.md#linux-beta)。

<a id="privacy"></a>

## 隐私

没有账号、广告、分析或遥测。历史记录和诊断信息保留在你的设备上。Android 应用通过 tikwm.com 查找 TikTok 视频，因此该服务会收到你查询的 TikTok 链接。

## 负责任地使用

请只下载你有权保存的媒体，并遵守各平台的服务条款。

<a id="license"></a>

## 参与贡献与许可证

欢迎贡献：请阅读 [CONTRIBUTING.md](CONTRIBUTING.md)（英文）。Keepin 采用 [MIT](LICENSE-MIT) **或** [GPL-3.0](LICENSE-GPL) 许可证，由你选择。
