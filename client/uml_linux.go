package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unicode"
	"unsafe"
)

const umlUsage = "uml status [--kit DIR] | uml boot [ubuntu|alpine] [--kit DIR] [--memory SIZE] [--network] [--disk FILE] [--read-only] [--init /PATH]"

var umlInventory = []string{
	"linux", "stub_exe", "initramfs-alpine.cpio.gz", "umnet", "passt", "ubuntu.ext4",
	"ubuntu-base-24.04.4-base-arm64.tar.gz", "mconsole.py", "RUN.md", "SHA256SUMS",
}

type umlOptions struct {
	verb, guest, kit, disk, init string
	memoryMiB                    int
	network, readOnly            bool
}

type umlPaths struct{ home string }

type umlLaunch struct {
	binary string
	args   []string
	disk   string
}

func parseUML(args []string) (umlOptions, error) {
	var o umlOptions
	if len(args) == 0 {
		return o, usage(umlUsage)
	}
	o.verb, args = args[0], args[1:]
	if o.verb != "status" && o.verb != "boot" {
		return o, usage(umlUsage)
	}
	flags := flag.NewFlagSet(o.verb, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&o.kit, "kit", "", "directory containing Linux UML runtime files")
	var mem string
	if o.verb == "boot" {
		o.guest = "ubuntu"
		if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
			o.guest, args = args[0], args[1:]
			if o.guest != "ubuntu" && o.guest != "alpine" {
				return o, usage(umlUsage)
			}
		}
		defaultMem := "512M"
		if o.guest == "alpine" {
			defaultMem = "256M"
		}
		flags.StringVar(&mem, "memory", defaultMem, "guest memory in MiB, or sizes like 1G")
		flags.BoolVar(&o.network, "network", false, "enable userspace networking via umnet/passt")
		if o.guest == "ubuntu" {
			flags.StringVar(&o.disk, "disk", "", "existing ext4 disk (defaults to ~/uml/ubuntu.ext4)")
			flags.BoolVar(&o.readOnly, "read-only", false, "attach disk read-only")
			flags.StringVar(&o.init, "init", "", "guest init program")
		}
	}
	if err := flags.Parse(args); err != nil {
		return o, err
	}
	if flags.NArg() != 0 {
		return o, usage(umlUsage)
	}
	if o.verb == "boot" {
		mib, err := parseUMLMemory(mem)
		if err != nil {
			return o, err
		}
		o.memoryMiB = mib
		if o.guest == "ubuntu" && o.init == "" {
			o.init = "/sbin/init"
			if o.readOnly {
				// A read-only guest is for recovery; normal system services
				// may need to write to the root filesystem.
				o.init = "/bin/bash"
			}
		}
	}
	return o, nil
}

func parseUMLMemory(value string) (int, error) {
	num := strings.ToUpper(value)
	factor := 1
	switch {
	case strings.HasSuffix(num, "G"):
		num, factor = strings.TrimSuffix(num, "G"), 1024
	case strings.HasSuffix(num, "M"):
		num = strings.TrimSuffix(num, "M")
	}
	n, err := strconv.Atoi(num)
	if err != nil || n < 1 || n > 4096/factor || n*factor < 64 {
		return 0, errors.New("--memory must be between 64M and 4096M (for example 256M or 1G)")
	}
	return n * factor, nil
}

func regularUMLFile(path string, exec bool) error {
	st, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	if exec && st.Mode().Perm()&0111 == 0 {
		return fmt.Errorf("%s is not executable", path)
	}
	return nil
}

func (p umlPaths) kit(override string) (string, error) {
	if override == "" {
		override = filepath.Join(p.home, "uml")
	}
	dir, err := filepath.Abs(override)
	if err != nil {
		return "", err
	}
	for _, name := range []string{"linux", "stub_exe"} {
		if err := regularUMLFile(filepath.Join(dir, name), true); err != nil {
			return "", fmt.Errorf("UML runtime unavailable: %w; select an existing kit with --kit DIR", err)
		}
	}
	return dir, nil
}

func (p umlPaths) bootSpec(o umlOptions) (umlLaunch, error) {
	kit, err := p.kit(o.kit)
	if err != nil {
		return umlLaunch{}, err
	}
	if !umlSafePath(kit) {
		return umlLaunch{}, errors.New("UML kit path cannot contain spaces, commas, or control characters")
	}
	boot := umlLaunch{binary: filepath.Join(kit, "linux"), args: []string{
		fmt.Sprintf("mem=%dM", o.memoryMiB), "stub_exe=" + filepath.Join(kit, "stub_exe"),
		"panic=-1", "con=null",
	}}
	if o.guest == "ubuntu" && o.init == "/sbin/init" {
		// Ubuntu's stock getty listens on tty1. Only one guest console
		// should read from the Termux terminal.
		boot.args = append(boot.args, "console=tty1", "con1=fd:0,fd:1")
	} else {
		boot.args = append(boot.args, "con0=fd:0,fd:1")
	}
	if o.guest == "alpine" {
		path := filepath.Join(kit, "initramfs-alpine.cpio.gz")
		if err := regularUMLFile(path, false); err != nil {
			return umlLaunch{}, fmt.Errorf("Alpine diagnostics require a local initramfs; use --kit DIR with an Alpine kit: %w", err)
		}
		boot.args = append(boot.args, "initrd="+path, "rdinit=/bin/sh")
	} else {
		disk := o.disk
		if disk == "" {
			// In particular, don't use the chroot rootfs or look in the module
			// for a disk. The existing user's VM remains the source of truth.
			disk = filepath.Join(p.home, "uml", "ubuntu.ext4")
		}
		disk, err = filepath.Abs(disk)
		if err != nil {
			return umlLaunch{}, err
		}
		if !umlSafePath(disk) || strings.ContainsRune(disk, ':') || !filepath.IsAbs(o.init) || !umlSafePath(o.init) {
			return umlLaunch{}, errors.New("use an absolute guest --init path; avoid spaces, commas, control characters, and colons in the disk path")
		}
		if err := checkUMLDisk(disk); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return umlLaunch{}, fmt.Errorf("Ubuntu disk not found at %s; use --disk FILE to select an existing image", disk)
			}
			return umlLaunch{}, err
		}
		device, mode := "ubd0=", "rw"
		if o.readOnly {
			device, mode = "ubd0r=", "ro"
		}
		boot.disk = disk
		boot.args = append(boot.args, device+disk, "root=/dev/ubda", mode, "init="+o.init)
	}
	if o.network {
		umnet, passt := filepath.Join(kit, "umnet"), filepath.Join(kit, "passt")
		for _, exe := range []string{umnet, passt} {
			if err := regularUMLFile(exe, true); err != nil {
				return umlLaunch{}, fmt.Errorf("--network: %w", err)
			}
		}
		boot.args = append([]string{"--passt", passt, "--dns", "1.1.1.1", "--", boot.binary}, boot.args...)
		boot.binary = umnet
	}
	return boot, nil
}

func umlSafePath(path string) bool {
	return strings.IndexFunc(path, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r) || unicode.IsControl(r)
	}) < 0
}

func checkUMLDisk(path string) error {
	if err := regularUMLFile(path, false); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var sig [2]byte
	// Linux ext2/3/4 superblock magic: 0xef53 at superblock + 0x38.
	if _, err := f.ReadAt(sig[:], 1024+0x38); err != nil || sig != [2]byte{0x53, 0xef} {
		return fmt.Errorf("%s is not a raw ext4-family disk image", path)
	}
	return nil
}

func guardUMLMemory(r io.Reader, guestMiB int) error {
	s := bufio.NewScanner(r)
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) < 2 || fields[0] != "MemAvailable:" {
			continue
		}
		available, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || available <= 0 {
			break
		}
		const hostReserveMiB = 256
		if available/1024 < int64(guestMiB+hostReserveMiB) {
			return fmt.Errorf("not enough available Android memory (%d MiB) for a %d MiB guest plus %d MiB host reserve; use --memory or free RAM", available/1024, guestMiB, hostReserveMiB)
		}
		return nil
	}
	return errors.New("cannot determine available Android memory from /proc/meminfo")
}

func (a cli) runUML(ctx context.Context, args []string) int {
	o, err := parseUML(args)
	if err != nil {
		fmt.Fprintln(a.err, err)
		return 2
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		fmt.Fprintln(a.err, "apatch-linux uml: set HOME to the Termux home directory")
		return 1
	}
	p := umlPaths{home: home}
	if o.verb == "status" {
		if err := showUMLStatus(a.out, p, o.kit); err != nil {
			fmt.Fprintf(a.err, "%s uml: %v\n", program, err)
			return 1
		}
		return 0
	}
	code, err := a.bootUML(ctx, p, o)
	if err != nil {
		fmt.Fprintf(a.err, "%s uml: %v\n", program, err)
	}
	return code
}

func showUMLStatus(w io.Writer, p umlPaths, override string) error {
	kit, err := p.kit(override)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "UML runtime: %s\nUML guest data: %s\n", kit, filepath.Join(p.home, "uml"))
	for _, name := range umlInventory {
		dir := kit
		switch name {
		case "ubuntu.ext4", "ubuntu-base-24.04.4-base-arm64.tar.gz", "mconsole.py", "RUN.md", "SHA256SUMS":
			dir = filepath.Join(p.home, "uml")
		}
		path := filepath.Join(dir, name)
		if err := regularUMLFile(path, false); err == nil {
			fmt.Fprintf(w, "  %-35s %s\n", name, path)
		} else if name == "ubuntu.ext4" {
			fmt.Fprintf(w, "  %-35s missing (supply an existing --disk to boot Ubuntu)\n", name)
		}
	}
	return nil
}

func (a cli) bootUML(ctx context.Context, p umlPaths, o umlOptions) (int, error) {
	if os.Getuid() == 0 || os.Geteuid() == 0 {
		return 1, errors.New("boot UML from a regular Termux shell; do not use su")
	}
	if runtime.GOARCH != "arm64" {
		return 1, errors.New("the UML kit needs an ARM64 Android host")
	}
	plan, err := p.bootSpec(o)
	if err != nil {
		return 1, err
	}
	mem, err := os.Open("/proc/meminfo")
	if err != nil {
		return 1, fmt.Errorf("check Android memory: %w", err)
	}
	err = guardUMLMemory(mem, o.memoryMiB)
	_ = mem.Close()
	if err != nil {
		return 1, err
	}
	if a.in == nil {
		return 1, errors.New("UML needs a terminal or pipe for its console")
	}
	fd := a.in.Fd()
	var saved syscall.Termios
	if ioctl(fd, syscall.TCGETS, unsafe.Pointer(&saved)) == nil {
		defer func() { _ = ioctl(fd, syscall.TCSETS, unsafe.Pointer(&saved)) }()
	}
	tmp, err := os.MkdirTemp(p.home, ".apatch-uml-")
	if err != nil {
		return 1, fmt.Errorf("prepare UML scratch: %w", err)
	}
	defer os.RemoveAll(tmp)
	cmd := exec.CommandContext(ctx, plan.binary, plan.args...)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = p.home, a.in, a.out, a.err
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	// The host shell can inherit a TMPDIR that does not exist inside Android
	// (or cannot be used by this UID). Keep the VM's backing files private.
	cmd.Env = append(cmd.Environ(), "HOME="+p.home, "TMPDIR="+tmp, "TMP="+tmp, "TEMP="+tmp)
	fmt.Fprintf(a.err, "Booting UML %s (%d MiB, network: %t).\n", o.guest, o.memoryMiB, o.network)
	if plan.disk != "" {
		mode := "read-write"
		if o.readOnly {
			mode = "read-only"
		}
		fmt.Fprintf(a.err, "Guest disk: %s (%s); init: %s.\n", plan.disk, mode, o.init)
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return 130, nil
		}
		var e *exec.ExitError
		if errors.As(err, &e) && e.ExitCode() > 0 {
			return e.ExitCode(), fmt.Errorf("guest process ended: %w", err)
		}
		return 1, fmt.Errorf("run %s: %w", plan.binary, err)
	}
	return 0, nil
}
