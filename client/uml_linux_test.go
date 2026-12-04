package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func writeUMLFixture(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
}

func fixtureKit(t *testing.T, dir string) {
	t.Helper()
	for _, file := range []string{"linux", "stub_exe", "umnet", "passt"} {
		writeUMLFixture(t, filepath.Join(dir, file), []byte(file), 0700)
	}
	writeUMLFixture(t, filepath.Join(dir, "initramfs-alpine.cpio.gz"), []byte("alpine"), 0600)
}

func TestUMLAlpineUsesExistingHomeKitAndNeverAttachesDisk(t *testing.T) {
	p := umlPaths{home: t.TempDir()}
	kit := filepath.Join(p.home, "uml")
	fixtureKit(t, kit)
	o, err := parseUML([]string{"boot", "alpine"})
	if err != nil {
		t.Fatal(err)
	}
	boot, err := p.bootSpec(o, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"mem=256M", "stub_exe=" + filepath.Join(kit, "stub_exe"), "panic=-1", "con=null", "con0=fd:0,fd:1", "initrd=" + filepath.Join(kit, "initramfs-alpine.cpio.gz"), "rdinit=/bin/sh"}
	if boot.binary != filepath.Join(kit, "linux") || !slices.Equal(boot.args, want) {
		t.Fatalf("unexpected boot command: %+v", boot)
	}
}

func TestUMLBootDefaultsToFullUbuntuWithoutAlpine(t *testing.T) {
	p := umlPaths{home: t.TempDir()}
	kit := filepath.Join(p.home, "uml")
	for _, exe := range []string{"linux", "stub_exe"} {
		writeUMLFixture(t, filepath.Join(kit, exe), []byte(exe), 0700)
	}
	disk := filepath.Join(kit, "ubuntu.ext4")
	image := make([]byte, 2048)
	copy(image[1080:], []byte{0x53, 0xef})
	writeUMLFixture(t, disk, image, 0600)
	want := umlLaunch{
		binary: filepath.Join(kit, "linux"),
		disk:   disk,
		args: []string{
			"mem=512M", "stub_exe=" + filepath.Join(kit, "stub_exe"), "panic=-1", "con=null",
			"console=tty1", "con1=fd:0,fd:1", "ubd0=" + disk, "root=/dev/ubda", "rw", "init=/sbin/init",
		},
	}
	for _, args := range [][]string{{"boot"}, {"boot", "ubuntu"}} {
		o, err := parseUML(args)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.bootSpec(o, "")
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%v: boot = %+v, %v; want %+v", args, got, err, want)
		}
	}
	readOnly, err := parseUML([]string{"boot", "--read-only", "--memory", "256M"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.bootSpec(readOnly, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{"mem=256M", "ubd0r=" + disk, "ro", "init=/bin/bash", "con0=fd:0,fd:1", "rootflags=noload"} {
		if !slices.Contains(got.args, arg) {
			t.Errorf("read-only boot is missing %q: %v", arg, got.args)
		}
	}
	override, err := parseUML([]string{"boot", "--init", "/bin/sh"})
	if err != nil || override.init != "/bin/sh" {
		t.Fatalf("explicit guest init was not preserved: %+v, %v", override, err)
	}
}

func TestUMLUbuntuUsesExistingHomeDiskEvenWithExplicitKit(t *testing.T) {
	p := umlPaths{home: t.TempDir()}
	kit := filepath.Join(p.home, "uml")
	runtimeKit := t.TempDir()
	fixtureKit(t, runtimeKit)
	disk := filepath.Join(kit, "ubuntu.ext4")
	image := make([]byte, 2048)
	copy(image[1080:], []byte{0x53, 0xef, 'a', 'b', 'c'})
	writeUMLFixture(t, disk, image, 0600)
	o, err := parseUML([]string{"boot", "ubuntu", "--kit", runtimeKit, "--network", "--memory", "1G", "--read-only"})
	if err != nil {
		t.Fatal(err)
	}
	boot, err := p.bootSpec(o, "")
	if err != nil {
		t.Fatal(err)
	}
	wantPrefix := []string{"--passt", filepath.Join(runtimeKit, "passt"), "--dns", "1.1.1.1", "--", filepath.Join(runtimeKit, "linux")}
	if boot.binary != filepath.Join(runtimeKit, "umnet") || !slices.Equal(boot.args[:len(wantPrefix)], wantPrefix) {
		t.Fatalf("unexpected network command: %+v", boot)
	}
	for _, arg := range []string{"mem=1024M", "ubd0r=" + disk, "root=/dev/ubda", "ro", "init=/bin/bash"} {
		if !slices.Contains(boot.args, arg) {
			t.Errorf("argument %q missing: %v", arg, boot.args)
		}
	}
	got, err := os.ReadFile(disk)
	if err != nil || !bytes.Equal(got, image) {
		t.Fatalf("disk changed during preflight: %v", err)
	}
}

func TestUMLPrefersInstalledSMPKitWithoutChangingGuestDisk(t *testing.T) {
	p := umlPaths{home: t.TempDir()}
	legacy := filepath.Join(p.home, "uml")
	fixtureKit(t, legacy)
	disk := filepath.Join(legacy, "ubuntu.ext4")
	image := make([]byte, 2048)
	copy(image[1080:], []byte{0x53, 0xef})
	writeUMLFixture(t, disk, image, 0600)
	kit := filepath.Join(p.home, "uml-smp")
	writeUMLFixture(t, filepath.Join(kit, "linux-bionic"), []byte("kernel"), 0700)
	writeUMLFixture(t, filepath.Join(kit, "stub_exe_bionic"), []byte("stub"), 0700)
	writeUMLFixture(t, filepath.Join(kit, "um-arm64-smp.config"), []byte("CONFIG_SMP=y\nCONFIG_NR_CPUS=16\n"), 0600)

	for _, tt := range []struct {
		flags []string
		cpus  string
	}{
		{nil, fmt.Sprintf("ncpus=%d", min(2, runtime.NumCPU()))},
		{[]string{"--cpus", "1"}, "ncpus=1"},
		{[]string{"--kit", kit, "--cpus", "4"}, "ncpus=4"},
	} {
		o, err := parseUML(append([]string{"boot", "--read-only"}, tt.flags...))
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.bootSpec(o, "")
		if err != nil || got.binary != filepath.Join(kit, "linux-bionic") || got.disk != disk {
			t.Fatalf("SMP boot used the wrong kernel or disk: %+v, %v", got, err)
		}
		for _, arg := range []string{"stub_exe=" + filepath.Join(kit, "stub_exe_bionic"), "seccomp=on", tt.cpus, "ubd0r=" + disk, "rootflags=noload"} {
			if !slices.Contains(got.args, arg) {
				t.Errorf("SMP boot is missing %q: %v", arg, got.args)
			}
		}
	}

	o, err := parseUML([]string{"boot", "--kit", legacy})
	if err != nil {
		t.Fatal(err)
	}
	rollback, err := p.bootSpec(o, "")
	if err != nil || rollback.binary != filepath.Join(legacy, "linux") || slices.Contains(rollback.args, "seccomp=on") {
		t.Fatalf("legacy rollback changed: %+v, %v", rollback, err)
	}
}

func TestUMLRejectsPartialSMPKitWithoutMixingBinaries(t *testing.T) {
	p := umlPaths{home: t.TempDir()}
	fixtureKit(t, filepath.Join(p.home, "uml"))
	kit := filepath.Join(p.home, "uml-smp")
	writeUMLFixture(t, filepath.Join(kit, "linux-bionic"), []byte("kernel"), 0700)
	writeUMLFixture(t, filepath.Join(kit, "stub_exe"), []byte("wrong stub"), 0700)
	o, err := parseUML([]string{"boot"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.bootSpec(o, ""); err == nil || !strings.Contains(err.Error(), "stub_exe_bionic") {
		t.Fatalf("expected an incomplete SMP kit error, got %v", err)
	}
}

func TestUMLTrialIsASystemdBootAndRejectsReadOnlyCombination(t *testing.T) {
	got, err := parseUML([]string{"boot", "ubuntu", "--trial"})
	if err != nil || got.init != "/sbin/init" || got.readOnly {
		t.Fatalf("trial must boot systemd, not the read-only recovery shell: %+v, %v", got, err)
	}
	for _, args := range [][]string{
		{"boot", "--trial", "--read-only"},
		{"boot", "--trial", "--init", "/bin/bash"},
		{"boot", "alpine", "--trial"},
	} {
		if _, err := parseUML(args); err == nil {
			t.Errorf("accepted incompatible trial options: %v", args)
		}
	}
}

func TestUMLTrialUsesPrivateOverlayAndLeavesBackingUntouched(t *testing.T) {
	p := umlPaths{home: t.TempDir()}
	original := filepath.Join(p.home, "uml")
	fixtureKit(t, original)
	disk := filepath.Join(original, "ubuntu.ext4")
	image := make([]byte, 2048)
	copy(image[1080:], []byte{0x53, 0xef})
	writeUMLFixture(t, disk, image, 0600)
	o, err := parseUML([]string{"boot", "--trial"})
	if err != nil {
		t.Fatal(err)
	}
	scratch := t.TempDir()
	overlay := filepath.Join(scratch, "ubuntu.cow")
	got, err := p.bootSpec(o, scratch)
	if err != nil || got.disk != disk {
		t.Fatalf("trial used wrong backing image: %+v, %v", got, err)
	}
	for _, arg := range []string{"ubd0=" + overlay + "," + disk, "rw", "init=/sbin/init"} {
		if !slices.Contains(got.args, arg) {
			t.Errorf("trial plan is missing %q: %v", arg, got.args)
		}
	}
	if slices.Contains(got.args, "ubd0="+disk) || slices.Contains(got.args, "rootflags=noload") {
		t.Fatalf("not a normal systemd boot over an overlay: %v", got.args)
	}
	if _, err := p.bootSpec(o, ""); err == nil {
		t.Fatal("trial boot fell back to the disk without private scratch")
	}
	for _, sep := range []string{",", ":"} {
		if _, err := p.bootSpec(o, scratch+sep+"bad"); err == nil {
			t.Errorf("accepted %q UBD separator in overlay path", sep)
		}
	}
	if _, err := os.Lstat(overlay); !os.IsNotExist(err) {
		t.Fatalf("preflight wrote the trial overlay: %v", err)
	}
	writeUMLFixture(t, overlay, []byte("existing"), 0600)
	if _, err := p.bootSpec(o, scratch); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("accepted an existing overlay: %v", err)
	}
	if backing, err := os.ReadFile(disk); err != nil || !bytes.Equal(backing, image) {
		t.Fatalf("trial preflight changed the backing image: %v", err)
	}
}

func TestUMLRejectsMissingAndInvalidImages(t *testing.T) {
	p := umlPaths{home: t.TempDir()}
	fixtureKit(t, filepath.Join(p.home, "uml"))
	// An available Alpine initramfs is not a fallback for a missing
	// Ubuntu disk; the default must report the missing image.
	o, err := parseUML([]string{"boot"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.bootSpec(o, ""); err == nil || !strings.Contains(err.Error(), "ubuntu.ext4") {
		t.Fatalf("missing disk: %v", err)
	}
	o.disk = filepath.Join(p.home, "raw.ext4")
	writeUMLFixture(t, o.disk, []byte("invalid"), 0600)
	if _, err := p.bootSpec(o, ""); err == nil || !strings.Contains(err.Error(), "not a raw ext4") {
		t.Fatalf("invalid disk: %v", err)
	}
	o.disk = filepath.Join(p.home, "ambiguous,raw.ext4")
	if _, err := p.bootSpec(o, ""); err == nil || !strings.Contains(err.Error(), "commas") {
		t.Fatalf("ambiguous path: %v", err)
	}
	for _, args := range [][]string{{"boot", "alpine", "--disk", o.disk}, {"boot", "alpine", "--memory", "8G"}, {"boot", "alpine", "--memory", "1M"}, {"boot", "none"}, {"status", "--network"}, {"boot", "--cpus", "-1"}, {"boot", "--cpus", "17"}} {
		if _, err := parseUML(args); err == nil {
			t.Errorf("accepted invalid command %v", args)
		}
	}
}

func TestUMLMemoryGuard(t *testing.T) {
	for _, tt := range []struct {
		available string
		ok        bool
	}{
		{"MemAvailable: 524288 kB\n", true},
		{"MemAvailable: 524287 kB\n", false},
		{"MemFree: 99999999 kB\n", false},
	} {
		if err := guardUMLMemory(strings.NewReader(tt.available), 256); (err == nil) != tt.ok {
			t.Errorf("%q: %v", tt.available, err)
		}
	}
}

func TestUMLStatusUsesNoChrootTransportAndReportsOriginalFiles(t *testing.T) {
	p := umlPaths{home: t.TempDir()}
	t.Setenv("HOME", p.home)
	kit := filepath.Join(p.home, "uml")
	fixtureKit(t, kit)
	for _, name := range umlInventory[5:] {
		writeUMLFixture(t, filepath.Join(kit, name), nil, 0600)
	}
	var out, stderr bytes.Buffer
	a := cli{out: &out, err: &stderr}
	if code := a.run(context.Background(), []string{"uml", "status"}); code != 0 || stderr.Len() != 0 {
		t.Fatalf("status %d: %s", code, stderr.String())
	}
	for _, name := range umlInventory {
		if !strings.Contains(out.String(), filepath.Join(kit, name)) {
			t.Errorf("%s missing from status: %s", name, out.String())
		}
	}
}

func TestChrootAndLegacyLoginHaveSameWireRequest(t *testing.T) {
	var first map[string]any
	for _, args := range [][]string{{"login", "ubuntu"}, {"chroot", "login", "ubuntu"}} {
		requests := make(chan map[string]any, 1)
		path := fixture(t, func(c *net.UnixConn) error {
			var req map[string]any
			if err := json.NewDecoder(bufio.NewReader(c)).Decode(&req); err != nil {
				return err
			}
			requests <- req
			for _, frame := range []string{`{"ok":true,"data":{"pid":11}}`, `{"ok":true,"data":{"exit":0}}`} {
				if err := sendControl(c, frame); err != nil {
					return err
				}
			}
			return nil
		})
		if code, _, stderr := invoke(t, path, nil, args...); code != 0 || stderr != "" {
			t.Fatalf("%v exited %d: %s", args, code, stderr)
		}
		req := <-requests
		if req["cmd"] != "run" {
			t.Fatal(fmt.Sprintf("login did not reach chroot run: %v", req))
		}
		if first != nil && !reflect.DeepEqual(first, req) {
			t.Errorf("prefixed login differs: %v != %v", first, req)
		}
		first = req
	}
}
