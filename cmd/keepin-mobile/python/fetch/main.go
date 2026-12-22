// Command fetch puts Python, yt-dlp and its certificates into the Android app's
// sources: go run ./cmd/keepin-mobile/python/fetch
//
// Each file is of a fixed version and checked against its SHA-256. Python's
// launcher is linked with the NDK, found in the Android SDK.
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
	"slices"
	"strings"
)

var sources = []struct{ url, sum string }{
	{"https://www.python.org/ftp/python/3.14.11/python-3.14.11-aarch64-linux-android.tar.gz", "7d4ee7897a964d7045a4f0938d19491583a5e747165d69ad25dfa038189e8ab4"},
	{"https://files.pythonhosted.org/packages/c8/b0/648ddb4e9c0a03af66f85e363f8034def1ca281c48e73118238e00676299/yt_dlp-2026.12.12-py3-none-any.whl", "76b13e5485f34841bf10807be1103bb9d8e0551c0aef9aedbfd0e8eb69d9d974"},
	{"https://files.pythonhosted.org/packages/6d/39/5eec3296860b94ac20bb8ed807725b88f6adfab3f343df592afd975f5f86/certifi-2026.11.20-py3-none-any.whl", "7422df25243767b9877031a2248cb14d09ddac9beee846f4cef3d5c9191d488f"},
}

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
	// has no use for.
	noFolder = []string{"config-3.14-aarch64-linux-android", "curses", "ensurepip", "idlelib", "lib-dynload", "pydoc_data", "site-packages", "sqlite3", "test", "tkinter", "turtledemo", "unittest", "venv", "wsgiref", "_pyrepl"}
	noModule = regexp.MustCompile(`^(_codecs_.*|_ctypes_test|_curses.*|_dbm|_lsprof|_multibytecodec|_remote_debugging|_sqlite3|_test.*|_xx.*|xx.*|readline|syslog)$`)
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

	code := map[string][]byte{}
	if err := python(files[0], code); err != nil {
		return err
	}
	for _, wheel := range files[1:] {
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
	if err := pack(srcMain+"assets/keepinpy.zip", code); err != nil {
		return err
	}
	return launcher()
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

// launcher links the program that is Python.
func launcher() error {
	sdk := os.Getenv("ANDROID_HOME")
	if sdk == "" {
		sdk = filepath.Join(os.Getenv("LOCALAPPDATA"), "Android", "Sdk")
	}
	found, _ := filepath.Glob(filepath.Join(sdk, "ndk", "*", "toolchains", "llvm", "prebuilt", "*", "bin", "clang*"))
	found = slices.DeleteFunc(found, func(p string) bool { b := filepath.Base(p); return b != "clang" && b != "clang.exe" })
	if len(found) == 0 {
		return errors.New("no NDK in the Android SDK; set ANDROID_HOME")
	}
	src := filepath.Join(os.TempDir(), "keepinpy.c")
	if err := os.WriteFile(src, []byte("int Py_BytesMain(int, char **);\nint main(int argc, char **argv) { return Py_BytesMain(argc, argv); }\n"), 0o644); err != nil {
		return err
	}
	defer os.Remove(src)
	cmd := exec.Command(found[len(found)-1], "--target=aarch64-linux-android26", "-O2", "-s", "-pie", "-fPIE",
		"-Wl,-z,max-page-size=16384", "-o", jni+"libkeepinpy.so", src, "-L"+jni, "-lpython3.14")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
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
