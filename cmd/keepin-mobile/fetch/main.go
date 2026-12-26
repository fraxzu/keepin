// Command fetch puts what the Android app carries of others into its sources:
// Python, yt-dlp, yt-dlp-ejs, QuickJS-NG, certifi, and LAME for MP3. Run it
// before mygo build: go run ./cmd/keepin-mobile/fetch
//
// Each file is of a fixed version and checked against its SHA-256. LAME and
// QuickJS-NG are compiled, and Python's launcher linked, with the NDK found in
// the Android SDK.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
)

var sources = []struct{ url, sum string }{
	{"https://www.python.org/ftp/python/3.14.11/python-3.14.11-aarch64-linux-android.tar.gz", "7d4ee7897a964d7045a4f0938d19491583a5e747165d69ad25dfa038189e8ab4"},
	{"https://files.pythonhosted.org/packages/c8/b0/648ddb4e9c0a03af66f85e363f8034def1ca281c48e73118238e00676299/yt_dlp-2026.12.12-py3-none-any.whl", "76b13e5485f34841bf10807be1103bb9d8e0551c0aef9aedbfd0e8eb69d9d974"},
	{"https://files.pythonhosted.org/packages/96/5b/283da7401a1450e3da44781dc95c6877ffb66769094e4cccf2a3f5443a66/yt_dlp_ejs-0.9.0-py3-none-any.whl", "26645e3c6ef8cf9fe1ecd99fbbc56c4e2571ee00d0e405bf042b8ceeed55659b"},
	{"https://files.pythonhosted.org/packages/6d/39/5eec3296860b94ac20bb8ed807725b88f6adfab3f343df592afd975f5f86/certifi-2026.11.20-py3-none-any.whl", "7422df25243767b9877031a2248cb14d09ddac9beee846f4cef3d5c9191d488f"},
	{lameURL, "9e429838b6f7d222c1c8b13aba22adf51a3dbb5e85ef835a1a9dc3d17967bb11"},
	{"https://github.com/quickjs-ng/quickjs/archive/refs/tags/v0.18.0.tar.gz", "28bcd89aa3683fd2a946537e5ce3f11cc46b5cbf3383c7561aaef3df5ff9f1dd"},
}

const lameURL = "https://downloads.sourceforge.net/project/lame/lame/4.1/lame-4.1.tar.gz"

const (
	lib     = "prefix/lib/"
	std     = lib + "python3.14/"
	dynload = std + "lib-dynload/"
	srcMain = "cmd/keepin-mobile/python/kotlin/src/main/"
	jni     = srcMain + "jniLibs/arm64-v8a/"
)

var (
	// shared are the libraries Python and its modules load.
	shared = []string{"libpython3.14.so", "libcrypto_python.so", "libssl_python.so"}
	// Folders of the standard library, and compiled modules, that yt-dlp
	// has no use for. Without zstd, servers answer with gzip.
	noFolder = []string{"config-3.14-aarch64-linux-android", "curses", "ensurepip", "idlelib", "lib-dynload", "pydoc_data", "site-packages", "sqlite3", "test", "tkinter", "turtledemo", "unittest", "venv", "wsgiref", "_pyrepl"}
	noModule = regexp.MustCompile(`^(_codecs_.*|_ctypes_test|_curses.*|_dbm|_lsprof|_multibytecodec|_remote_debugging|_sqlite3|_test.*|_xx.*|xx.*|_zstd|readline|syslog)$`)
)

func main() {
	log.SetFlags(0)
	if _, err := os.Stat("mygo.json"); err != nil {
		log.Fatal("run this from the repository's root")
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	var files [][]byte
	for _, s := range sources {
		b, err := download(s.url, s.sum)
		if err != nil {
			return err
		}
		files = append(files, b)
	}
	for _, d := range []string{srcMain + "jniLibs", srcMain + "assets"} {
		if err := os.RemoveAll(d); err != nil {
			return err
		}
	}
	if err := errors.Join(os.MkdirAll(jni, 0o755), os.MkdirAll(srcMain+"assets", 0o755)); err != nil {
		return err
	}
	// The app's own license and the notices go into the APK as well.
	for _, name := range []string{"LICENSE-MIT", "LICENSE-GPL", "THIRD_PARTY_NOTICES.md"} {
		b, err := os.ReadFile(name)
		if err == nil {
			err = os.WriteFile(srcMain+"assets/"+name, b, 0o644)
		}
		if err != nil {
			return err
		}
	}

	code := map[string][]byte{}
	if err := python(files[0], code); err != nil {
		return err
	}
	for _, wheel := range files[1:4] {
		z, err := zip.NewReader(bytes.NewReader(wheel), int64(len(wheel)))
		if err != nil {
			return err
		}
		for _, f := range z.File {
			if strings.HasSuffix(f.Name, "/") || strings.Contains(f.Name, ".data/") {
				continue
			}
			r, err := f.Open()
			if err != nil {
				return err
			}
			b, err := io.ReadAll(r)
			r.Close()
			if err != nil {
				return err
			}
			code[f.Name] = b
		}
	}
	if err := trim(code); err != nil {
		return err
	}
	if err := pack(srcMain+"assets/keepinpy.zip", code); err != nil {
		return err
	}
	clang, err := findClang()
	if err != nil {
		return err
	}
	return errors.Join(launcher(clang), lame(clang, files[4]), quickjs(clang, files[5]))
}

// python writes the libraries of the release in tgz, and adds its standard
// library to code.
func python(tgz []byte, code map[string][]byte) error {
	gz, err := gzip.NewReader(bytes.NewReader(tgz))
	if err != nil {
		return err
	}
	for t := tar.NewReader(gz); ; {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(h.Name)
		if h.Typeflag != tar.TypeReg {
			continue
		}
		out := ""
		if n, ok := strings.CutPrefix(name, dynload); ok {
			if n, _, _ = strings.Cut(n, "."); !noModule.MatchString(n) {
				out = "libpy_" + n + ".so"
			}
		} else if n, ok := strings.CutPrefix(name, std); ok {
			top, _, sub := strings.Cut(n, "/")
			if (strings.HasSuffix(n, ".py") || n == "LICENSE.txt") && !(sub && slices.Contains(noFolder, top)) {
				if code[n], err = io.ReadAll(t); err != nil {
					return err
				}
			}
		} else if n, ok := strings.CutPrefix(name, lib); ok && slices.Contains(shared, n) {
			out = n
		}
		if out != "" {
			b, err := io.ReadAll(t)
			if err != nil {
				return err
			}
			if err := os.WriteFile(jni+out, b, 0o755); err != nil {
				return err
			}
		}
	}
}

// pack writes the same bytes for the same files.
func pack(dst string, files map[string][]byte) error {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestCompression) })
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		w, err := z.Create(n)
		if err != nil {
			return err
		}
		if _, err := w.Write(files[n]); err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	fmt.Printf("%s: %d files, %d bytes\n", dst, len(names), buf.Len())
	return os.WriteFile(dst, buf.Bytes(), 0o644)
}

func findClang() (string, error) {
	sdk := os.Getenv("ANDROID_HOME")
	if sdk == "" {
		sdk = filepath.Join(os.Getenv("LOCALAPPDATA"), "Android", "Sdk")
	}
	found, _ := filepath.Glob(filepath.Join(sdk, "ndk", "*", "toolchains", "llvm", "prebuilt", "*", "bin", "clang*"))
	found = slices.DeleteFunc(found, func(p string) bool { b := filepath.Base(p); return b != "clang" && b != "clang.exe" })
	if len(found) == 0 {
		return "", errors.New("no NDK in the Android SDK; set ANDROID_HOME")
	}
	return found[len(found)-1], nil
}

func compile(clang, dir string, args ...string) error {
	cmd := exec.Command(clang, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, os.Stdout, os.Stderr
	return cmd.Run()
}

// launcher links the program that is Python.
func launcher(clang string) error {
	src := filepath.Join(os.TempDir(), "keepinpy.c")
	if err := os.WriteFile(src, []byte("int Py_BytesMain(int, char **);\nint main(int argc, char **argv) { return Py_BytesMain(argc, argv); }\n"), 0o644); err != nil {
		return err
	}
	defer os.Remove(src)
	return compile(clang, "", "--target=aarch64-linux-android26", "-O2", "-s", "-pie", "-fPIE",
		"-Wl,-z,max-page-size=16384", "-o", jni+"libkeepinpy.so", src, "-L"+jni, "-lpython3.14")
}

// lameConfig stands for the config.h that LAME's configure would write.
const lameConfig = `#define HAVE_ERRNO_H 1
#define HAVE_FCNTL_H 1
#define HAVE_INTTYPES_H 1
#define HAVE_LIMITS_H 1
#define HAVE_STDINT_H 1
#define HAVE_STDIO_H 1
#define HAVE_STDLIB_H 1
#define HAVE_STRINGS_H 1
#define HAVE_STRING_H 1
#define HAVE_STRNLEN 1
#define HAVE_SYS_TYPES_H 1
#define HAVE_UNISTD_H 1
#define LAME_LIBRARY_BUILD 1
#define PACKAGE "lame"
#define STDC_HEADERS 1
#define TAKEHIRO_IEEE754_HACK 1
#define USE_FAST_LOG 1
#define ieee754_float32_t float
#define ieee754_float64_t double
#ifdef __aarch64__
#define HAVE_NEON_INTRINSICS 1
#else
#define HAVE_SSE2_INTRINSICS 1
#endif
`

// lame compiles LAME's encoder, unmodified, into one object for each
// processor, which the Go linker adds to the package mp3.
func lame(clang string, tgz []byte) error {
	const dst = "cmd/keepin-mobile/mp3/"
	dir, err := os.MkdirTemp("", "keepin-lame-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	var sources []string
	var header []byte
	gz, err := gzip.NewReader(bytes.NewReader(tgz))
	if err != nil {
		return err
	}
	for t := tar.NewReader(gz); ; {
		h, err := t.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		// lame-4.1/include/lame.h, lame-4.1/libmp3lame/*.c and vector/*.c
		_, name, _ := strings.Cut(path.Clean(h.Name), "/")
		if name == "COPYING" { // its license goes into the APK
			b, err := io.ReadAll(t)
			if err == nil {
				err = os.WriteFile(srcMain+"assets/LAME-COPYING.txt", b, 0o644)
			}
			if err != nil {
				return err
			}
			continue
		}
		folder, ext := path.Dir(name), path.Ext(name)
		if h.Typeflag != tar.TypeReg || ext != ".c" && ext != ".h" ||
			folder != "include" && folder != "libmp3lame" && folder != "libmp3lame/vector" {
			continue
		}
		b, err := io.ReadAll(t)
		if err != nil {
			return err
		}
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, b, 0o644)); err != nil {
			return err
		}
		if ext == ".c" && name != "libmp3lame/mpglib_interface.c" { // it reads MP3
			sources = append(sources, name)
		}
		if name == "include/lame.h" {
			header = b
		}
	}
	if len(sources) == 0 || header == nil {
		return errors.New("LAME's archive is not as expected")
	}
	slices.Sort(sources)
	if err := os.WriteFile(filepath.Join(dir, "config.h"), []byte(lameConfig), 0o644); err != nil {
		return err
	}
	for arch, target := range map[string]string{"arm64": "aarch64-linux-android26", "amd64": "x86_64-linux-android26"} {
		objects, errs := make([]string, len(sources)), make([]error, len(sources))
		var wg sync.WaitGroup
		slots := make(chan struct{}, max(runtime.NumCPU()/2, 1))
		for i, src := range sources {
			objects[i] = arch + "-" + strings.TrimSuffix(path.Base(src), ".c") + ".o"
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				if err := compile(clang, dir, "--target="+target, "-O3", "-ffast-math", "-fPIC", "-fvisibility=hidden", "-fstack-protector-strong",
					"-DHAVE_CONFIG_H", "-I.", "-Iinclude", "-Ilibmp3lame", "-c", src, "-o", objects[i]); err != nil {
					errs[i] = fmt.Errorf("LAME's %s: %w", src, err)
				}
			})
		}
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			return err
		}
		joined := "lame_android_" + arch + ".syso"
		if err := compile(clang, dir, append([]string{"--target=" + target, "-r", "-nostdlib", "-o", joined}, objects...)...); err != nil {
			return err
		}
		b, err := os.ReadFile(filepath.Join(dir, joined))
		if err != nil {
			return err
		}
		if err := os.WriteFile(dst+joined, b, 0o644); err != nil {
			return err
		}
		fmt.Printf("%s: %d bytes\n", dst+joined, len(b))
	}
	// Last: the package converts once this header is there.
	return os.WriteFile(dst+"lame.h", header, 0o644)
}

// quickjs compiles the QuickJS-NG CLI into jniLibs/arm64-v8a/libqjs.so for
// yt-dlp's YouTube EJS solver.
func quickjs(clang string, tgz []byte) error {
	dir, err := os.MkdirTemp("", "keepin-qjs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	gz, err := gzip.NewReader(bytes.NewReader(tgz))
	if err != nil {
		return err
	}
	for t := tar.NewReader(gz); ; {
		h, err := t.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		_, name, _ := strings.Cut(path.Clean(h.Name), "/")
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if name == "LICENSE" {
			b, err := io.ReadAll(t)
			if err == nil {
				err = os.WriteFile(srcMain+"assets/QUICKJS-LICENSE.txt", b, 0o644)
			}
			if err != nil {
				return err
			}
			continue
		}
		if ext := path.Ext(name); ext != ".c" && ext != ".h" {
			continue
		}
		b, err := io.ReadAll(t)
		if err != nil {
			return err
		}
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, b, 0o644)); err != nil {
			return err
		}
	}
	args := []string{
		"--target=aarch64-linux-android26",
		"-std=gnu11", "-O2", "-s", "-pie", "-fPIE", "-funsigned-char",
		"-DQUICKJS_NG_BUILD", "-D_GNU_SOURCE", "-DQJS_BUILD_LIBC",
		"-I.",
		"-Wl,-z,max-page-size=16384",
		"-o", "libqjs.so",
		"dtoa.c", "libregexp.c", "libunicode.c", "quickjs.c", "quickjs-libc.c",
		"gen/repl.c", "gen/standalone.c", "qjs.c",
		"-lm", "-ldl", "-pthread",
	}
	if err := compile(clang, dir, args...); err != nil {
		return fmt.Errorf("QuickJS-NG: %w", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "libqjs.so"))
	if err != nil {
		return err
	}
	fmt.Printf("%s: %d bytes\n", jni+"libqjs.so", len(b))
	return os.WriteFile(jni+"libqjs.so", b, 0o755)
}

// download returns the file at url, from the cache when it was fetched
// before, only if its SHA-256 is sum.
func download(url, sum string) ([]byte, error) {
	dir := filepath.Join("dist", "android", "python")
	file := filepath.Join(dir, path.Base(url))
	ok := func(b []byte) bool { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) == sum }
	if b, err := os.ReadFile(file); err == nil && ok(b) {
		return b, nil
	}
	fmt.Println("Downloading", url)
	resp, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if !ok(b) {
		return nil, fmt.Errorf("%s is not the file expected", url)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return b, os.WriteFile(file, b, 0o644)
}
