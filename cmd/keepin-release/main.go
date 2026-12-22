// Command keepin-release is the owner's release tool for the update
// channel (PRD 9.4). It never ships with Keepin and needs no network.
//
//	keepin-release keygen -out DIR
//	    makes an Ed25519 key pair: DIR\keepin-update-<id>.pem, the private
//	    key, which stays offline and is never committed, and
//	    DIR\keepin-update-<id>.pub, the public key a build carries.
//	keepin-release sign -key FILE[,FILE…] -app Keepin.exe -version V -url URL -out manifest.json
//	    writes the signed manifest of a release, from the file's size and
//	    SHA-256, and checks it the way Keepin will before writing it.
//	keepin-release verify -manifest manifest.json -keys B64[,B64…] [-app Keepin.exe]
//	    checks a manifest (and the file it names) the way Keepin will.
//	keepin-release keys -keys B64[,B64…] [-threshold N]
//	    checks public keys the way a build reads them (build.ps1 runs it).
//
// docs/RELEASING.md tells the steps.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"keepin.my.id/desktop/internal/selfupdate"
	"keepin.my.id/desktop/internal/update"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, time.Now); err != nil {
		fmt.Fprintln(os.Stderr, "keepin-release:", err)
		os.Exit(1)
	}
}

const usage = `usage:
  keepin-release keygen -out DIR
  keepin-release sign -key FILE[,FILE...] -app FILE -version V -url URL -out FILE
                      [-notes URL] [-channel stable] [-serial N] [-expires 2160h]
  keepin-release verify -manifest FILE -keys B64[,B64...] [-threshold N] [-app FILE] [-running V]
  keepin-release keys -keys B64[,B64...] [-threshold N]`

// probe asks a build its version; tests replace it.
var probe = func(app string) (string, error) {
	return selfupdate.RunProbe(context.Background(), app)
}

// probeAPK reads the version of an APK, which this computer cannot run, with
// aapt2 of the Android SDK. The APK must be Keepin's own.
var probeAPK = func(app string) (string, error) {
	sdk := os.Getenv("ANDROID_HOME")
	if sdk == "" {
		sdk = filepath.Join(os.Getenv("LOCALAPPDATA"), "Android", "Sdk")
	}
	found, _ := filepath.Glob(filepath.Join(sdk, "build-tools", "*", "aapt2*"))
	if len(found) == 0 {
		return "", errors.New("no aapt2 in the Android SDK; set ANDROID_HOME")
	}
	b, err := exec.Command(found[len(found)-1], "dump", "badging", app).Output()
	if err != nil {
		return "", err
	}
	return versionOfAPK(string(b))
}

var badging = regexp.MustCompile(`(?m)^package: name='([^']*)' versionCode='[0-9]+' versionName='([^']*)'`)

func versionOfAPK(dump string) (string, error) {
	m := badging.FindStringSubmatch(dump)
	if m == nil || m[1] != androidID {
		return "", errors.New("not Keepin's APK")
	}
	return m[2], nil
}

// androidID is the identifier in mygo.json.
const androidID = "id.my.keepin.android"

func run(args []string, out io.Writer, now func() time.Time) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	switch args[0] {
	case "keygen":
		dir := fs.String("out", "", "folder for the key pair (offline media)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *dir == "" {
			return errors.New("keygen: -out is required")
		}
		k, err := keygen(*dir)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "private key: %s\n  keep it offline, back it up, never commit or upload it\n", k.Private)
		fmt.Fprintf(out, "public key:  %s\n  %s\n", k.PublicFile, k.Public)
		fmt.Fprintf(out, "key id:      %s\n", k.ID)
		fmt.Fprintf(out, "build with:  scripts\\build.ps1 -UpdateKeys %s -UpdateURL <manifest address>\n", k.Public)
		return nil
	case "sign":
		var o signOptions
		keys := fs.String("key", "", "private key files, comma-separated")
		fs.StringVar(&o.App, "app", "", "the release's Keepin.exe, or its APK")
		fs.StringVar(&o.Version, "version", "", "the release version, as the build stamped it")
		fs.StringVar(&o.URL, "url", "", "HTTPS address the file is downloaded from")
		fs.StringVar(&o.Notes, "notes", "", "HTTPS address of the release notes")
		fs.StringVar(&o.Channel, "channel", "stable", "release channel: stable, beta, android-stable or android-beta")
		fs.Int64Var(&o.Serial, "serial", 0, "manifest serial, higher than every earlier one (default: now, in Unix seconds)")
		fs.DurationVar(&o.Valid, "expires", 90*24*time.Hour, "how long clients believe the manifest")
		dst := fs.String("out", "", "manifest file to write")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *keys == "" || *dst == "" {
			return errors.New("sign: -key and -out are required")
		}
		o.Keys = strings.Split(*keys, ",")
		o.Now = now()
		o.Probe = probe
		if strings.HasPrefix(o.Channel, update.Android+"-") {
			o.Probe = probeAPK
		}
		raw, m, err := sign(o)
		if err != nil {
			return err
		}
		if err := writeNew(*dst, raw); err != nil {
			return err
		}
		fmt.Fprintf(out, "%s: %s %s, %d bytes, sha256 %s, serial %d, expires %s\n",
			*dst, m.Channel, m.App.Version, m.App.Size, m.App.SHA256, m.Version, m.Expires.Format(time.RFC3339))
		return nil
	case "keys":
		keys := fs.String("keys", "", "public keys, standard base64, comma-separated")
		threshold := fs.String("threshold", "", "signatures needed (default 1)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		k, err := update.ParseKeys(*keys, *threshold)
		if err != nil {
			return err
		}
		for id := range k.Public {
			fmt.Fprintf(out, "key id %s\n", id)
		}
		fmt.Fprintf(out, "threshold %d of %d\n", k.Threshold, len(k.Public))
		return nil
	case "verify":
		var o verifyOptions
		file := fs.String("manifest", "", "manifest file")
		fs.StringVar(&o.Keys, "keys", "", "public keys, standard base64, comma-separated")
		fs.StringVar(&o.Threshold, "threshold", "", "signatures needed (default 1)")
		fs.StringVar(&o.App, "app", "", "the file the manifest names, to check")
		fs.StringVar(&o.Running, "running", "", "a running version to compare with (default: the manifest's)")
		fs.StringVar(&o.Channel, "channel", "stable", "release channel")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *file == "" || o.Keys == "" {
			return errors.New("verify: -manifest and -keys are required")
		}
		raw, err := os.ReadFile(*file)
		if err != nil {
			return err
		}
		o.Now = now()
		m, err := verify(raw, o)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "ok: %s %s, %d bytes, serial %d, expires %s\n",
			m.Channel, m.App.Version, m.App.Size, m.Version, m.Expires.Format(time.RFC3339))
		return nil
	}
	return errors.New(usage)
}
