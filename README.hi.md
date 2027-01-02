<p align="center"><a href="README.md">English</a> · <a href="README.id.md">Bahasa Indonesia</a> · <a href="README.es.md">Español</a> · <a href="README.ru.md">Русский</a> · <strong>हिन्दी</strong> · <a href="README.pt-BR.md">Português (Brasil)</a> · <a href="README.zh-CN.md">简体中文</a></p>

<div align="center">

<img src="docs/images/keepin-mark.svg" alt="Keepin" width="96" height="96" />

# Keepin

### वेब के वीडियो और ऑडियो अपने ही कंप्यूटर या फ़ोन पर सहेजें।

Windows और Android के लिए हल्का, नेटिव डाउनलोडर। YouTube, TikTok, Instagram, Facebook, X या सात और साइटों का लिंक पेस्ट करें, क्वालिटी चुनें और ऐसी फ़ाइल पाएँ जो हर जगह चले। न खाता, न विज्ञापन, न टेलीमेट्री।

[![CI](https://github.com/fraxzu/keepin/actions/workflows/ci.yml/badge.svg)](https://github.com/fraxzu/keepin/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/fraxzu/keepin?include_prereleases&label=release)](https://github.com/fraxzu/keepin/releases)
[![Downloads](https://img.shields.io/github/downloads/fraxzu/keepin/total)](https://github.com/fraxzu/keepin/releases)
[![Go](https://img.shields.io/github/go-mod/go-version/fraxzu/keepin)](go.mod)
[![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Android-0078D4)](#download)
[![License: MIT or GPL-3.0](https://img.shields.io/badge/license-MIT%20or%20GPL--3.0-blue)](#license)

[**डाउनलोड**](#download) · [**सुविधाएँ**](#features) · [**Android**](#android) · [**गोपनीयता**](#privacy) · [**बदलाव सूची (अंग्रेज़ी)**](CHANGELOG.md)

<br />

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/download-dark.png" />
  <img src="docs/images/download-light.png" alt="Windows पर Keepin की डाउनलोड स्क्रीन" width="880" />
</picture>

</div>

> [!NOTE]
> यह [अंग्रेज़ी README](README.md) का संक्षिप्त अनुवाद है। अंतर होने पर अंग्रेज़ी संस्करण ही सबसे नया माना जाए।

इंस्टॉल करने से पहले [ज्ञात समस्याएँ](README.md#known-issues) (अंग्रेज़ी) पढ़ें।

<a id="features"></a>

## सुविधाएँ

- **बारह प्लेटफ़ॉर्म:** YouTube, TikTok, Instagram, Facebook, X, Threads, Pinterest, Douyin, Bilibili, Bstation, Shopee Video और RedNote। [विवरण अंग्रेज़ी में](README.md#platforms)।
- **तस्वीरों वाली पोस्ट:** TikTok, Instagram, Douyin और RedNote की फ़ोटो पोस्ट तस्वीरों के रूप में सहेजी जाती हैं, सभी या सिर्फ़ आपकी चुनी हुई।
- **सिर्फ़ ज़रूरी हिस्सा:** शुरुआत और अंत बताएँ, और वही हिस्सा दोबारा एन्कोड किए बिना सहेजा जाता है।
- **अपना प्लेयर:** सहेजे गए वीडियो Keepin के अंदर ही देखें, और कई वीडियो सहेजने से पहले भी।
- **सहेजने से पहले देखें:** हर लिंक के लिए वास्तव में उपलब्ध क्वालिटी (4K तक) और फ़ाइल का आकार दिखता है।
- **हर जगह चलने वाली फ़ाइलें:** YouTube वीडियो दोबारा एन्कोड किए बिना MP4 में सहेजे जाते हैं।
- **ऑडियो** M4A, WebM/Opus या MP3 में (Windows पर MP3 के लिए वैकल्पिक FFmpeg चाहिए)।
- **कतार** में रोकें, जारी रखें और फिर कोशिश करें। रुका हुआ डाउनलोड सहेजे गए डेटा से आगे बढ़ता है।
- **इतिहास** में खोज और प्लेटफ़ॉर्म फ़िल्टर।
- **अपनी पसंद का रूप:** सत्रह थीम, अपना रंग और बैकग्राउंड, आपकी अपनी तस्वीर से भी।
- **नेटवर्क:** प्रॉक्सी (HTTP, HTTPS, SOCKS), सिर्फ़ IPv4 या IPv6, और HTTPS पर DNS।
- **छोटा और नेटिव:** [MyGo](https://github.com/egoist/mygo) से बना एक ही Go प्रोग्राम, जिसमें कोई ब्राउज़र इंजन नहीं है।
- ऐप हिन्दी समेत सत्रह भाषाओं में है, हल्की और गहरी थीम के साथ।

<a id="download"></a>

## डाउनलोड

सभी पैकेज [रिलीज़ पेज](https://github.com/fraxzu/keepin/releases) पर हैं। 64-बिट Windows 10 या 11 पर पोर्टेबल ZIP को एक्सट्रैक्ट करके `Keepin.exe` चलाएँ, या इंस्टॉलर का उपयोग करें। पहली बार खुलने पर Keepin, yt-dlp डाउनलोड करने की अनुमति माँगता है। पैकेजों पर अभी Authenticode हस्ताक्षर नहीं है, इसलिए Windows चेतावनी दे सकता है: पहले [SHA-256 जाँचें](README.md#verify-your-download)।

## Android

Android ऐप के लिए Android 8 या नया और ARM64 फ़ोन चाहिए। डाउनलोड बैकग्राउंड में चलते हैं, लिंक शेयर मेन्यू से भेजे जा सकते हैं, और फ़ाइलें गैलरी या संगीत में कॉपी की जा सकती हैं (Android 10 और नया)। इंस्टॉल करने के लिए फ़ोन पर APK खोलें और ब्राउज़र या फ़ाइल मैनेजर को ऐप इंस्टॉल करने की अनुमति दें। इसे Android 15 वाले एक फ़ोन पर परखा गया है, और इसकी ज़्यादातर सुविधाएँ Android 9 के एमुलेटर पर भी; Android 8 और 10 से 14 पर परीक्षण नहीं हुआ है।

## Linux (बीटा)

0.6.0 से Keepin Linux x64 और ARM64 के लिए भी है, जहाँ GTK 4.14 या उससे नया हो, जैसे Ubuntu 24.04, Debian 13 या Fedora 40. पैकेज: `.deb`, `.rpm`, Arch के लिए `PKGBUILD`, और `install.sh` वाला आर्काइव. नया वर्शन आने पर Keepin बताता है और आप उसे रिलीज़ पेज से खुद इंस्टॉल करते हैं. [इंस्टॉल कैसे करें (अंग्रेज़ी में)](README.md#linux-beta).

<a id="privacy"></a>

## गोपनीयता

न खाता, न विज्ञापन, न एनालिटिक्स, न टेलीमेट्री। इतिहास और डायग्नोस्टिक्स आपके डिवाइस पर ही रहते हैं। Android ऐप TikTok वीडियो tikwm.com के ज़रिए खोजता है, इसलिए वह सेवा आपके खोजे गए TikTok लिंक प्राप्त करती है।

## ज़िम्मेदारी से उपयोग

केवल वही मीडिया डाउनलोड करें जिसे सहेजने का आपको अधिकार है, और हर प्लेटफ़ॉर्म की शर्तों का पालन करें।

<a id="license"></a>

## योगदान और लाइसेंस

योगदान का स्वागत है: [CONTRIBUTING.md](CONTRIBUTING.md) (अंग्रेज़ी) पढ़ें। Keepin आपकी पसंद के अनुसार [MIT](LICENSE-MIT) **या** [GPL-3.0](LICENSE-GPL) लाइसेंस के तहत है।
