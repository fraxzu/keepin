<p align="center"><a href="README.md">English</a> · <a href="README.id.md">Bahasa Indonesia</a> · <strong>简体中文</strong> · <a href="README.hi.md">हिन्दी</a> · <a href="README.es.md">Español</a> · <a href="README.pt-BR.md">Português (Brasil)</a> · <a href="README.ru.md">Русский</a></p>

<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/keepin-mark-dark.svg" />
  <img src="docs/images/keepin-mark-light.svg" alt="Keepin" width="96" height="96" />
</picture>

# Keepin

### 把网络上的视频和音频保存到自己的电脑或手机。

适用于 Windows 和 Android 的轻量原生下载工具。粘贴 YouTube、TikTok、Instagram、Facebook 或 X 的链接，选择画质，即可得到随处都能播放的文件。无需账号，没有广告，没有遥测。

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

Keepin 目前处于**公开测试阶段**。安装前请阅读[已知问题](README.md#known-issues)（英文）。

<a id="features"></a>

## 功能

- **五个平台：** YouTube、TikTok、Instagram、Facebook 和 X。
- **先看再存：** 每个链接都会显示视频实际提供的画质（最高 4K）和文件大小。
- **随处可播的文件：** YouTube 视频保存为 MP4，不重新编码。
- **音频**可保存为 M4A、WebM/Opus 或 MP3（在 Windows 上，MP3 需要可选组件 FFmpeg）。
- **下载队列**支持暂停、继续和重试。中断的下载会从已保存的数据继续。
- **历史记录**支持搜索和按平台筛选。
- **小巧原生：** 使用 [MyGo](https://github.com/egoist/mygo) 构建的单个 Go 程序，不含浏览器引擎。
- 应用界面提供印尼语和英语，以及浅色和深色主题。

<a id="download"></a>

## 下载

所有安装包都在[发布页面](https://github.com/fraxzu/keepin/releases)。在 64 位 Windows 10 或 11 上，可解压便携版 ZIP 并运行 `Keepin.exe`，也可使用安装程序。首次启动时，Keepin 会在征得你同意后下载 yt-dlp。安装包尚未进行 Authenticode 签名，Windows 可能会发出警告：请先[核对 SHA-256](README.md#verify-your-download)。

## Android

Android 应用需要 Android 8 或更高版本以及 ARM64 手机。下载可在后台进行，可通过“分享”菜单接收链接，并可将文件复制到图库（Android 10 及以上）。APK **尚未发布**；目前可以[从源代码构建](docs/DEVELOPMENT.md)（英文）。仅在一部 Android 15 手机上测试过。

<a id="privacy"></a>

## 隐私

没有账号、广告、分析或遥测。历史记录和诊断信息保留在你的设备上。Android 应用通过 tikwm.com 查找 TikTok 视频，因此该服务会收到你查询的 TikTok 链接。

## 负责任地使用

请只下载你有权保存的媒体，并遵守各平台的服务条款。

<a id="license"></a>

## 参与贡献与许可证

欢迎贡献：请阅读 [CONTRIBUTING.md](CONTRIBUTING.md)（英文）。Keepin 采用 [MIT](LICENSE-MIT) **或** [GPL-3.0](LICENSE-GPL) 许可证，由你选择。
