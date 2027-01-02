<p align="center"><a href="README.md">English</a> · <a href="README.id.md">Bahasa Indonesia</a> · <a href="README.es.md">Español</a> · <a href="README.ru.md">Русский</a> · <a href="README.hi.md">हिन्दी</a> · <strong>Português (Brasil)</strong> · <a href="README.zh-CN.md">简体中文</a></p>

<div align="center">

<img src="docs/images/keepin-mark.svg" alt="Keepin" width="96" height="96" />

# Keepin

### Salve vídeos e áudios da web no seu próprio computador ou celular.

Um baixador nativo e leve para Windows e Android. Cole um link do YouTube, TikTok, Instagram, Facebook, X ou de mais sete sites, escolha a qualidade e receba um arquivo que toca em qualquer lugar. Sem conta, sem anúncios, sem telemetria.

[![CI](https://github.com/fraxzu/keepin/actions/workflows/ci.yml/badge.svg)](https://github.com/fraxzu/keepin/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/fraxzu/keepin?include_prereleases&label=release)](https://github.com/fraxzu/keepin/releases)
[![Downloads](https://img.shields.io/github/downloads/fraxzu/keepin/total)](https://github.com/fraxzu/keepin/releases)
[![Go](https://img.shields.io/github/go-mod/go-version/fraxzu/keepin)](go.mod)
[![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Android-0078D4)](#download)
[![License: MIT or GPL-3.0](https://img.shields.io/badge/license-MIT%20or%20GPL--3.0-blue)](#license)

[**Download**](#download) · [**Recursos**](#features) · [**Android**](#android) · [**Privacidade**](#privacy) · [**Registro de mudanças (inglês)**](CHANGELOG.md)

<br />

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/download-dark.png" />
  <img src="docs/images/download-light.png" alt="Tela de download do Keepin no Windows" width="880" />
</picture>

</div>

> [!NOTE]
> Esta é uma tradução resumida do [README em inglês](README.md). Se houver diferenças, a versão em inglês é a mais recente.

Leia os [problemas conhecidos](README.md#known-issues) (em inglês) antes de instalar.

<a id="features"></a>

## Recursos

- **Doze plataformas:** YouTube, TikTok, Instagram, Facebook, X, Threads, Pinterest, Douyin, Bilibili, Bstation, Shopee Video e RedNote. [Detalhes, em inglês](README.md#platforms).
- **Publicações de fotos:** as do TikTok, Instagram, Douyin e RedNote são salvas como imagens, todas ou só as que você escolher.
- **Só a parte que você quer:** informe o início e o fim, e essa parte é salva sem recodificação.
- **Player próprio:** assista ao que você salvou dentro do Keepin e a muitos vídeos antes de salvar.
- **Veja antes de salvar:** cada link mostra as qualidades que o vídeo realmente oferece, até 4K, com o tamanho.
- **Arquivos que tocam em qualquer lugar:** vídeos do YouTube são salvos em MP4 sem recodificação.
- **Áudio** em M4A, WebM/Opus ou MP3 (no Windows, o MP3 precisa do FFmpeg, que é opcional).
- **Fila** com opções para pausar, continuar e tentar de novo. Um download interrompido continua a partir dos dados já salvos.
- **Histórico** com busca e filtro por plataforma.
- **Do seu jeito:** dezessete temas, uma cor própria e um fundo, inclusive com uma imagem sua.
- **Rede:** proxy (HTTP, HTTPS, SOCKS), só IPv4 ou IPv6, e DNS sobre HTTPS.
- **Pequeno e nativo:** um único programa em Go com [MyGo](https://github.com/egoist/mygo), sem motor de navegador.
- O aplicativo está em dezessete idiomas, incluindo português do Brasil, com tema claro e escuro.

## Download

Todos os pacotes estão na [página de versões](https://github.com/fraxzu/keepin/releases). No Windows 10 ou 11 de 64 bits, extraia o ZIP portátil e execute `Keepin.exe`, ou use o instalador. Na primeira abertura, o Keepin pede permissão para baixar o yt-dlp. Os pacotes ainda não têm assinatura Authenticode, então o Windows pode mostrar um aviso: [confira antes o SHA-256](README.md#verify-your-download).

## Android

O aplicativo precisa do Android 8 ou mais recente em um celular ARM64. Os downloads continuam em segundo plano, links podem vir do menu Compartilhar e os arquivos podem ser copiados para a galeria ou para Música (Android 10 ou mais recente). Para instalar, abra o APK no celular e permita que o navegador ou o gerenciador de arquivos instale aplicativos. Foi testado em um celular com Android 15 e, na maior parte, em um emulador com Android 9; o Android 8 e as versões 10 a 14 não foram testados.

## Linux (beta)

A partir da 0.6.0 há o Keepin para Linux x64 e ARM64 com GTK 4.14 ou mais recente, como Ubuntu 24.04, Debian 13 ou Fedora 40. Os pacotes são `.deb`, `.rpm`, `PKGBUILD` para Arch e um arquivo com `install.sh`. O Keepin avisa quando há uma versão nova, e você a instala pela página da versão. [Como instalar (em inglês)](README.md#linux-beta).

<a id="privacy"></a>

## Privacidade

Sem conta, anúncios, análise de uso ou telemetria. O histórico e os diagnósticos ficam no seu dispositivo. O aplicativo Android encontra vídeos do TikTok pelo tikwm.com, então esse serviço recebe os links do TikTok que você consultar.

## Uso responsável

Baixe apenas mídias que você tem o direito de salvar e siga os termos de cada plataforma.

<a id="license"></a>

## Contribuição e licença

Contribuições são bem-vindas: leia o [CONTRIBUTING.md](CONTRIBUTING.md) (em inglês). O Keepin usa a licença [MIT](LICENSE-MIT) **ou** [GPL-3.0](LICENSE-GPL), à sua escolha.
