package main

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

// versionCode orders the releases for Android, which refuses an update with
// a lower one: 0.5.0-beta.3 is 50003 and 0.5.0, after its betas, 50099.
func versionCode(version string) (int, error) {
	var major, minor, patch, beta int
	if n, _ := fmt.Sscanf(version, "%d.%d.%d-beta.%d", &major, &minor, &patch, &beta); n < 4 {
		beta = 99
		if back := fmt.Sprintf("%d.%d.%d", major, minor, patch); n != 3 || back != version {
			return 0, fmt.Errorf("version %q", version)
		}
	}
	if minor > 99 || patch > 99 || beta < 1 || beta > 99 {
		return 0, fmt.Errorf("version %q does not fit", version)
	}
	return ((major*100+minor)*100+patch)*100 + beta, nil
}

func TestVersionCode(t *testing.T) {
	last := 500 // 0.5.0-beta.2, before the codes were set by hand
	for _, v := range []string{"0.5.0-beta.3", "0.5.0-beta.10", "0.5.0", "0.5.1", "0.6.0-beta.1", "0.6.0", "1.0.0"} {
		code, err := versionCode(v)
		if err != nil || code <= last {
			t.Errorf("%s: %d after %d, %v", v, code, last, err)
		}
		last = code
	}
	for _, v := range []string{"0.5", "0.5.0-rc.1", "0.5.0-beta.0", "0.100.0"} {
		if code, err := versionCode(v); err == nil {
			t.Errorf("%s: %d", v, code)
		}
	}
	b, err := os.ReadFile("../../mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Version string
		Android struct{ VersionCode int }
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if want, err := versionCode(c.Version); err != nil || c.Android.VersionCode != want {
		t.Errorf("mygo.json: %s has code %d, want %d (%v)", c.Version, c.Android.VersionCode, want, err)
	}
}
