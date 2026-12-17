# Third-party notices

Keepin Desktop is licensed under `MIT OR GPL-3.0-only`. The components below
are compiled into `keepin-engine.exe` (Phase 1). Each license is permissive
and compatible with both of Keepin's licenses.

| Component | Version | License | Used for |
| --- | --- | --- | --- |
| [Go standard library](https://go.dev/) | 1.27.4 | BSD-3-Clause | Runtime, HTTP, JSON, files |
| [github.com/Eyevinn/mp4ff](https://github.com/Eyevinn/mp4ff) | v0.65.0 | MIT | Reading and writing MP4 boxes |
| [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) | v0.51.0 | BSD-3-Clause | Windows APIs (Downloads folder, free space, file moves) |

Test-only dependency, not linked into any executable:
[github.com/go-test/deep](https://github.com/go-test/deep) v1.1.0 (MIT), used by mp4ff's tests.

Keepin Desktop does not bundle yt-dlp, FFmpeg or Deno. From Phase 3 they are
optional components that Keepin installs only with the user's permission,
from their official releases, each under its own license.

The YouTube client approach (asking YouTube's player API as the visionOS app)
follows the documentation of [MixMusic](https://github.com/fzn0x/mixmusic)
(`docs/streams.md`, MIT OR GPL-3.0-only). No MixMusic code is copied.

---

## mp4ff — MIT License

```
MIT License

Copyright (c) 2019-2022 Edgeware AB, 2023- Eyevinn Technology AB

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Go standard library and golang.org/x/sys — BSD-3-Clause

```
Copyright 2009 The Go Authors.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google LLC nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```
