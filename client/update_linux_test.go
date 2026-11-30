package main

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseComparison(t *testing.T) {
	for _, tt := range []struct{ current, latest, kind string }{
		{"v0.5.6", "v0.5.6.1", "subpatch"}, {"v0.5.6.1", "v0.5.7", "patch"},
		{"v0.5.6.1", "v0.6.0", "minor"}, {"v0.5.6.1", "v1.0.0", "MAJOR"},
		{"v0.5.6.1", "v0.5.6", ""}, {"v0.5.6.0", "v0.5.6", ""},
		{"v0.6.0-rc.1", "v0.6.0", "stable"},
		{"v0.6.0-rc.9", "v0.6.0.1", "subpatch"},
		{"v0.6.0-rc.1", "v0.5.6", ""},
		{"v0.5.6", "v0.6.0-rc.1", ""},
		{"v0.5.6", "v0.6.0-beta.1", ""},
		{"dev", "v0.5.6", "minor"},
	} {
		if got := updateKind(tt.current, tt.latest); got != tt.kind {
			t.Errorf("from %s to %s = %q, want %q", tt.current, tt.latest, got, tt.kind)
		}
	}
}

func TestUpdaterDoesNotOfferUnpublishedOrPrereleaseBuilds(t *testing.T) {
	for _, flag := range []string{"draft", "prerelease"} {
		t.Run(flag, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprintf(w, `{"tag_name":"v99.0.0",%q:true}`, flag)
			}))
			defer srv.Close()
			u := updater{client: srv.Client(), api: srv.URL}
			rel, err := u.latest(context.Background())
			if err != nil || rel.Tag != "" {
				t.Fatalf("latest = %q, %v; want no stable release", rel.Tag, err)
			}
		})
	}
}

func tinyModuleZIP(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, err := z.Create("module.prop")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintln(f, "id=apatch_chroot"); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestUpdaterChecksAndOnlyPublishesACompleteDownload(t *testing.T) {
	archive := tinyModuleZIP(t)
	for _, tc := range []struct {
		name string
		body []byte
		code int
	}{
		{"valid", archive, 0}, {"broken", []byte("not a zip"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/latest" {
					fmt.Fprintf(w, `{"tag_name":"v99.0.0","assets":[{"name":"apatch-chroot.zip","browser_download_url":"http://%s/zip"}]}`, r.Host)
					return
				}
				_, _ = w.Write(tc.body)
			}))
			defer srv.Close()
			dest := filepath.Join(t.TempDir(), "apatch-chroot.zip")
			old := []byte("previous download")
			if err := os.WriteFile(dest, old, 0600); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			a := cli{out: &out, err: &out, updater: updater{client: srv.Client(), api: srv.URL + "/latest", dest: dest}}
			if code := a.run(context.Background(), []string{"update"}); code != 1 || !strings.Contains(out.String(), "UPDATE AVAILABLE") {
				t.Fatalf("check-update code=%d: %s", code, out.String())
			}
			out.Reset()
			if code := a.run(context.Background(), []string{"self-update"}); code != tc.code {
				t.Fatalf("self-update code=%d: %s", code, out.String())
			}
			want := archive
			if tc.code != 0 {
				want = old
			}
			if actual, err := os.ReadFile(dest); err != nil || !bytes.Equal(actual, want) {
				t.Fatalf("download contents: %q (%v)", actual, err)
			}
			files, err := os.ReadDir(filepath.Dir(dest))
			if err != nil || len(files) != 1 {
				t.Fatalf("temporary download not cleaned up: %v (%v)", files, err)
			}
		})
	}
}

func TestPlatformResolverKeepsHTTPHostname(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("requires Python resolver")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, r.Host)
	}))
	defer srv.Close()
	tr := &http.Transport{DialContext: platformDialer(python)}
	defer tr.CloseIdleConnections()
	u := updater{client: &http.Client{Transport: tr}}
	url := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	resp, err := u.get(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil || buf.String() != strings.TrimPrefix(url, "http://") {
		t.Fatalf("hostname = %q, err = %v", buf.String(), err)
	}
}
