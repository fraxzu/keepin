package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An APK is signed for Android's channels after its version was read from
// it, and is never verified as Windows'.
func TestSignAnAPK(t *testing.T) {
	dir := t.TempDir()
	k, err := keygen(filepath.Join(dir, "keys"))
	if err != nil {
		t.Fatal(err)
	}
	apk, out := filepath.Join(dir, "keepin-0.4.0.apk"), filepath.Join(dir, "android-stable.json")
	os.WriteFile(apk, []byte("an APK"), 0o600)
	was, ran := probeAPK, probe
	defer func() { probeAPK, probe = was, ran }()
	probe = func(string) (string, error) { return "", errors.New("an APK does not run here") }
	probeAPK = func(string) (string, error) { return "0.4.0", nil }
	args := func(version string) []string {
		return []string{"sign", "-channel", "android-stable", "-key", k.Private, "-app", apk, "-version", version, "-url", "https://example.invalid/k.apk", "-out", out}
	}
	var said bytes.Buffer
	if err := run(args("0.4.1"), &said, time.Now); err == nil || !strings.Contains(err.Error(), "0.4.0") {
		t.Fatalf("another version than the APK's: %v", err)
	}
	if err := run(args("0.4.0"), &said, time.Now); err != nil {
		t.Fatal(err)
	}
	verify := func(ch string) error {
		return run([]string{"verify", "-channel", ch, "-manifest", out, "-keys", k.Public, "-app", apk}, &said, time.Now)
	}
	if err := verify("android-stable"); err != nil {
		t.Error(err)
	}
	if err := verify("stable"); err == nil {
		t.Error("Android's manifest verifies as Windows'")
	}
}

func TestVersionOfAPK(t *testing.T) {
	const ours = "package: name='id.my.keepin.android' versionCode='400' versionName='0.4.0' platformBuildVersionName='16'\nsdkVersion:'26'\n"
	if v, err := versionOfAPK(ours); v != "0.4.0" || err != nil {
		t.Errorf("%q, %v", v, err)
	}
	for _, dump := range []string{"", strings.Replace(ours, "android'", "qa'", 1)} {
		if v, err := versionOfAPK(dump); err == nil {
			t.Errorf("%q gives %q", dump, v)
		}
	}
}
