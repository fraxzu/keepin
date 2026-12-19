package components

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditFutureLayout(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"same_layout", `{"schemaVersion":2,"components":{}}`},
		{"new_layout", `{"schemaVersion":2,"components":[{"name":"yt-dlp","version":"3"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			r := e.pub.exeRelease("1", []byte("tool 1"))
			writeState(t, e.dir, tc.body)
			m := e.manager(t, r)
			if !errors.Is(m.Problem(), ErrNewerState) {
				t.Errorf("expected newer state; got %v", m.Problem())
			}
			err := m.Install(YtDlp)
			if !errors.Is(err, ErrNewerState) {
				t.Errorf("Install should be refused, got %v", err)
			}
			st := settle(t, m, YtDlp)
			if e.pub.hit("/v1/SUMS") != 0 {
				t.Errorf("contacted test publisher; final phase=%s", st.Phase)
			}
			after, err := os.ReadFile(filepath.Join(e.dir, stateFile))
			if err != nil || string(after) != tc.body {
				t.Errorf("future components.json replaced; backup exists=%v", exists(filepath.Join(e.dir, stateFile+".damaged")))
			}
		})
	}
}

func TestAuditRequiredFiles(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		omitInRecord, missingOnDisk bool
	}{
		{"complete", false, false}, {"missing_file", false, true}, {"incomplete_record", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			archive := zipOf(t, map[string]string{"ff/bin/ffmpeg.exe": "ffmpeg version 9.1 libmp3lame", "ff/bin/avcodec.dll": "synthetic library"})
			r := e.pub.zipRelease(archive, []File{{"ff/bin/ffmpeg.exe", "ffmpeg.exe"}, {"ff/bin/avcodec.dll", "avcodec.dll"}}, "ffmpeg.exe", "libmp3lame")
			m := e.manager(t, r)
			if err := m.Install(FFmpeg); err != nil {
				t.Fatal(err)
			}
			st := settle(t, m, FFmpeg)
			if st.Phase != Ready {
				t.Fatalf("setup: %v", st)
			}
			if tc.omitInRecord {
				file := filepath.Join(e.dir, stateFile)
				b, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				var data struct {
					SchemaVersion int                 `json:"schemaVersion"`
					Components    map[Name]*Installed `json:"components"`
				}
				if err := json.Unmarshal(b, &data); err != nil {
					t.Fatal(err)
				}
				delete(data.Components[FFmpeg].Files, "avcodec.dll")
				b, err = json.Marshal(data)
				if err != nil {
					t.Fatal(err)
				}
				writeState(t, e.dir, string(b))
			}
			if tc.missingOnDisk {
				if err := os.Remove(filepath.Join(e.dir, st.Installed.Dir, "avcodec.dll")); err != nil {
					t.Fatal(err)
				}
			}
			restart := e.manager(t, r)
			ready := restart.Status(FFmpeg).Phase == Ready
			lease, err := restart.Acquire(FFmpeg)
			if lease != nil {
				defer lease.Release()
			}
			if tc.missingOnDisk && (ready || err == nil) {
				t.Errorf("mandatory DLL absent yet ready=%v lease=%v", ready, lease != nil)
			}
			if !tc.missingOnDisk && (!ready || err != nil) {
				t.Errorf("complete installation unavailable: %v", err)
			}
		})
	}
}
