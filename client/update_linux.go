package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	releaseAPI  = "https://api.github.com/repos/Developer-lfierro743/apatch-chroot/releases/latest"
	releasePage = "https://github.com/Developer-lfierro743/apatch-chroot/releases/latest"
	zipName     = "apatch-chroot.zip"
	maxZIPBytes = 64 << 20
)

type updater struct {
	client    *http.Client
	api, dest string
}

func defaultUpdater() updater {
	client := &http.Client{}
	if runtime.GOOS == "android" {
		// This binary has no cgo, so Go's built-in DNS would try a Linux
		// /etc/resolv.conf instead of Android's per-network resolver. Reuse
		// the Termux Python already required by the broker to do getaddrinfo.
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.DialContext = platformDialer(termuxPrefix + "/bin/python3")
		client.Transport = tr
	}
	return updater{client: client, api: releaseAPI, dest: filepath.Join("/sdcard/Download", zipName)}
}

func platformDialer(python string) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		dial := net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}
		if net.ParseIP(host) != nil {
			return dial.DialContext(ctx, network, address)
		}
		const lookup = `import socket, sys
try:
    for ip in dict.fromkeys(r[4][0] for r in socket.getaddrinfo(sys.argv[1], None, 0, socket.SOCK_STREAM)):
        print(ip)
except OSError as e:
    sys.exit(str(e))`
		result, err := exec.CommandContext(ctx, python, "-I", "-c", lookup, host).Output()
		if err != nil {
			return nil, fmt.Errorf("resolve %s through Android: %w", host, err)
		}
		last := fmt.Errorf("no addresses for %s", host)
		for _, ip := range strings.Fields(string(result)) {
			if net.ParseIP(ip) == nil {
				continue
			}
			conn, err := dial.DialContext(ctx, network, net.JoinHostPort(ip, port))
			if err == nil {
				return conn, nil
			}
			last = err
		}
		return nil, last
	}
}

type release struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		Name string
		URL  string `json:"browser_download_url"`
	}
}

func (r release) zipURL() string {
	var fallback string
	for _, a := range r.Assets {
		if a.Name == zipName && a.URL != "" {
			return a.URL
		}
		if fallback == "" && strings.HasSuffix(a.Name, ".zip") {
			fallback = a.URL
		}
	}
	return fallback
}

func (u updater) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", program+"/"+version)
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("HTTP %s", resp.Status)
	}
	return resp, nil
}

func (u updater) latest(ctx context.Context) (release, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var payload struct {
		release
		Draft      bool `json:"draft"`
		Prerelease bool `json:"prerelease"`
	}
	resp, err := u.get(ctx, u.api)
	if err != nil {
		return release{}, err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&payload); err != nil {
		return release{}, err
	}
	// GitHub's /releases/latest normally excludes both. Fail closed if a
	// non-stable release is ever returned, even with a stable-looking tag.
	if payload.Draft || payload.Prerelease {
		return release{}, nil
	}
	return payload.release, nil
}

var versionTag = regexp.MustCompile(`^v?([0-9]+(\.[0-9]+){2,3})(-rc\.[1-9][0-9]*)?$`)

func parseTag(tag string) (parts [4]uint64, rc, ok bool) {
	m := versionTag.FindStringSubmatch(tag)
	if m == nil {
		return parts, false, false
	}
	for i, n := range strings.Split(m[1], ".") {
		value, err := strconv.ParseUint(n, 10, 64)
		if err != nil {
			return [4]uint64{}, false, false
		}
		parts[i] = value
	}
	return parts, m[3] != "", true
}

func updateKind(current, latest string) string {
	c, currentRC, currentOK := parseTag(current)
	l, latestRC, latestOK := parseTag(latest)
	if !latestOK || latestRC || (!currentOK && current != "dev") {
		return ""
	}
	for i := range c {
		if l[i] < c[i] {
			return ""
		}
		if l[i] > c[i] {
			return [...]string{"MAJOR", "minor", "patch", "subpatch"}[i]
		}
	}
	if currentRC {
		return "stable" // same numeric version, but the final build supersedes the RC
	}
	return ""
}

func (a cli) update(ctx context.Context, download bool) int {
	w, u := a.out, a.updater
	if !download {
		fmt.Fprintf(w, "installed: %s\n", version)
	}
	rel, err := u.latest(ctx)
	if err != nil {
		if download {
			fmt.Fprintf(w, "could not reach GitHub — check your network and try again: %v\n", err)
			return 1
		}
		fmt.Fprintf(w, "could not check for updates: %v\ncheck manually: %s\n", err, releasePage)
		return 0
	}
	if rel.Tag == "" {
		fmt.Fprintln(w, "no release found upstream.")
		if download {
			return 1
		}
		return 0
	}
	kind := updateKind(version, rel.Tag)
	if kind == "" {
		_, installedRC, _ := parseTag(version)
		if installedRC {
			fmt.Fprintf(w, "no newer stable release (latest stable: %s).\n", rel.Tag)
		} else if download {
			fmt.Fprintf(w, "you're already on the latest (%s).\n", version)
		} else {
			fmt.Fprintf(w, "latest:    %s  — you're up to date.\n", rel.Tag)
		}
		return 0
	}
	if download {
		return a.downloadUpdate(ctx, rel)
	}
	fmt.Fprintf(w, "latest:    %s  ← %s UPDATE AVAILABLE\n", rel.Tag, kind)
	if url := rel.zipURL(); url != "" {
		fmt.Fprintf(w, "download:  %s\n", url)
	}
	fmt.Fprintf(w, "or visit:  %s\nthen flash the zip in APatch and reboot.\n", releasePage)
	return 1
}

func (a cli) downloadUpdate(ctx context.Context, rel release) int {
	w, u := a.out, a.updater
	url := rel.zipURL()
	if url == "" {
		fmt.Fprintf(w, "release %s has no zip asset — get it manually: %s\n", rel.Tag, releasePage)
		return 1
	}
	fmt.Fprintf(w, "downloading %s → %s\n", rel.Tag, u.dest)
	size, err := u.download(ctx, url)
	if err != nil {
		fmt.Fprintf(w, "download failed: %v\nget it manually: %s\n", err, url)
		return 1
	}
	fmt.Fprintf(w, "downloaded %d bytes to %s\n\nTo install:\n  1. APatch → Modules → Install from storage\n  2. Pick %s\n  3. Reboot\n", size, u.dest, u.dest)
	return 0
}

func (u updater) download(ctx context.Context, url string) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	resp, err := u.get(ctx, url)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.ContentLength > maxZIPBytes {
		return 0, errors.New("release ZIP exceeds size limit")
	}
	dir := filepath.Dir(u.dest)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return 0, err
	}
	f, err := os.CreateTemp(dir, ".apatch-chroot-*.part")
	if err != nil {
		return 0, err
	}
	defer os.Remove(f.Name())
	size, copyErr := io.Copy(f, io.LimitReader(resp.Body, maxZIPBytes+1))
	if copyErr == nil && size > maxZIPBytes {
		copyErr = errors.New("release ZIP exceeds size limit")
	}
	if copyErr == nil {
		copyErr = checkModuleZIP(f, size)
	}
	if closeErr := f.Close(); copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		return 0, copyErr
	}
	// Do not clobber a previous download unless this transfer is complete.
	return size, os.Rename(f.Name(), u.dest)
}

func checkModuleZIP(r io.ReaderAt, size int64) error {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return err
	}
	for _, f := range z.File {
		if f.Name == "module.prop" && !f.FileInfo().IsDir() {
			return nil
		}
	}
	return errors.New("release ZIP has no module.prop")
}
