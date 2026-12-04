// apatch-linux runs UML as the calling user or sends chroot requests to the
// existing privileged APatch core. The apatch-chroot name remains an alias.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const program = "apatch-linux"

// The module build sets this from module.prop, the release version source.
var version = "dev"

type cli struct {
	in        *os.File
	out, err  io.Writer
	transport transport
	updater   updater
	width     int
	color     bool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	width, color := terminalWidth(os.Stderr, os.Stdout, os.Stdin)
	if width == 0 {
		width, _ = strconv.Atoi(os.Getenv("COLUMNS"))
	}
	a := cli{in: os.Stdin, out: os.Stdout, err: os.Stderr, width: width, color: color,
		transport: transport{
			paths: []string{brokerSocket, "/data/local/tmp/apatch-chroot.sock", "/dev/apatch-chroot.sock"},
			wait:  20 * time.Second, startBroker: spawnBroker,
		},
		updater: defaultUpdater(),
	}
	code := a.run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

func (a cli) run(ctx context.Context, argv []string) int {
	chrootOnly := len(argv) > 0 && argv[0] == "chroot"
	if chrootOnly {
		argv = argv[1:]
		if len(argv) == 0 || (len(argv) == 1 && (argv[0] == "--help" || argv[0] == "-h")) {
			a.showHelp([]string{"help", "chroot"})
			return 0
		}
	}
	if a.showHelp(argv) {
		return 0
	}
	if !chrootOnly && argv[0] == "uml" {
		return a.runUML(ctx, argv[1:])
	}
	if argv[0] == "--version" {
		fmt.Fprintln(a.out, version)
		return 0
	}
	call, err := parseCommand(argv)
	if err != nil {
		fmt.Fprintln(a.err, err)
		return 2
	}
	var code int
	switch call.Cmd {
	case "check-update", "self-update":
		code = a.update(ctx, call.Cmd == "self-update")
	default:
		code, err = a.exchange(ctx, call)
	}
	if ctx.Err() != nil {
		return 130
	}
	if err != nil {
		var netErr net.Error
		switch {
		case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE), errors.Is(err, net.ErrClosed):
			fmt.Fprintf(a.err, "%s: daemon connection lost (%v). Run '%s ping' and check the APatch module's daemon.log.\n", program, err, program)
		case errors.As(err, &netErr) && netErr.Timeout():
			fmt.Fprintf(a.err, "%s: daemon timed out (%v). Run '%s ping'.\n", program, err, program)
		default:
			fmt.Fprintf(a.err, "%s: %v\n", program, err)
		}
		return 1
	}
	return code
}

type invocation struct {
	request
	pty, noInput bool
}

func withArgs(cmd string, args map[string]any) invocation {
	return invocation{request: request{Cmd: cmd, Args: args}}
}

func usage(s string) error { return fmt.Errorf("usage: %s %s", program, s) }

func parseCommand(argv []string) (invocation, error) {
	cmd, args := argv[0], argv[1:]
	switch cmd {
	case "update", "check-update":
		return withArgs("check-update", nil), nil
	case "ping", "info", "stats", "list", "ports", "self-update":
		return withArgs(cmd, nil), nil
	case "install":
		if len(args) < 1 || len(args) > 2 {
			return invocation{}, usage("install IMAGE [AS_NAME]")
		}
		m := map[string]any{"image": args[0]}
		if len(args) == 2 {
			m["name"] = args[1]
		}
		return withArgs(cmd, m), nil
	case "remove", "kill":
		if len(args) != 1 {
			return invocation{}, usage(cmd + " NAME")
		}
		return withArgs(cmd, map[string]any{"name": args[0]}), nil
	case "convert":
		return parseConvert(args)
	case "login", "run", "exec":
		return parseSession(cmd, args)
	case "desktop":
		return parseDesktop(args)
	case "clone":
		if len(args) != 2 {
			return invocation{}, usage("clone SRC DST")
		}
		return withArgs(cmd, map[string]any{"src": args[0], "dst": args[1]}), nil
	case "push", "pull":
		if len(args) != 3 {
			if cmd == "push" {
				return invocation{}, usage("push NAME HOST_SRC CONTAINER_DEST")
			}
			return invocation{}, usage("pull NAME CONTAINER_SRC HOST_DEST")
		}
		return withArgs(cmd, map[string]any{"name": args[0], "src": args[1], "dest": args[2]}), nil
	case "service":
		const verbs = "disable enable is-active is-enabled list-units reload restart start status stop"
		if len(args) < 2 || len(args) > 3 {
			return invocation{}, fmt.Errorf("%w\n  verbs: %s", usage("service NAME VERB [UNIT]"), verbs)
		}
		if !strings.Contains(" "+verbs+" ", " "+args[1]+" ") || strings.ContainsAny(args[1], " \t\n") {
			return invocation{}, fmt.Errorf("error: unknown service verb '%s'. Use one of: %s", args[1], verbs)
		}
		m := map[string]any{"name": args[0], "verb": args[1], "unit": nil}
		if len(args) == 3 {
			m["unit"] = args[2]
		}
		return withArgs(cmd, m), nil
	case "setuser":
		if len(args) < 1 || len(args) > 2 {
			return invocation{}, usage("setuser NAME [USER]")
		}
		user := "root"
		if len(args) == 2 {
			user = args[1]
		}
		return withArgs(cmd, map[string]any{"name": args[0], "user": user}), nil
	default:
		return invocation{}, fmt.Errorf("unknown command: %s", cmd)
	}
}

func parseConvert(args []string) (invocation, error) {
	m := map[string]any{}
	var pos []string
	for _, arg := range args {
		switch {
		case arg == "--move":
			m["move"] = true
		case strings.HasPrefix(arg, "--"):
			return invocation{}, fmt.Errorf("error: unknown convert option %q", arg)
		default:
			pos = append(pos, arg)
		}
	}
	if len(pos) < 1 || len(pos) > 2 {
		return invocation{}, usage("convert NAME [AS_NAME] [--move]")
	}
	m["name"] = pos[0]
	if len(pos) == 2 {
		m["as_name"] = pos[1]
	}
	return withArgs("convert", m), nil
}

var sessionFlags = map[string]string{
	"--init": "use_init", "--box64": "use_box64", "--root": "as_root",
	"--shared-display": "shared_display", "--shared-x11": "shared_display",
	"--shared-audio": "shared_audio", "--shared-sound": "shared_audio",
	"--shared-storage": "shared_storage", "--keep-sysadmin": "keep_sysadmin",
}

func parseSession(cmd string, args []string) (invocation, error) {
	want := cmd + " NAME [flags]"
	if cmd == "run" {
		want += " [-- CMD...]"
	} else if cmd == "exec" {
		want += " -- CMD [ARG...]"
	}
	if len(args) == 0 {
		return invocation{}, usage(want)
	}
	m := map[string]any{"name": args[0], "user": nil, "hardened": true}
	for _, key := range sessionFlags {
		m[key] = false
	}
	var command []string
	for i := 1; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			command = append(command, args[i+1:]...)
			break
		}
		if key, ok := sessionFlags[arg]; ok {
			m[key] = true
			continue
		}
		switch arg {
		case "--no-harden":
			m["hardened"] = false
		case "--user":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
				return invocation{}, errors.New("error: --user requires a user name")
			}
			i++
			m["user"] = args[i]
		default:
			command = append(command, arg)
		}
	}
	if cmd == "exec" && len(command) == 0 {
		return invocation{}, usage(want)
	}
	if cmd == "login" || len(command) == 0 {
		command = []string{"/bin/bash", "-l"}
	}
	m["command"] = command
	if cmd == "login" {
		cmd = "run"
	}
	call := withArgs(cmd, m)
	call.pty = cmd == "run"
	return call, nil
}

func parseDesktop(args []string) (invocation, error) {
	m := map[string]any{"user": nil, "as_root": false, "check": false, "shared_audio": false}
	options := true
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if options && arg == "--" {
			options = false
			continue
		}
		if !options || !strings.HasPrefix(arg, "-") {
			if _, seen := m["name"]; seen {
				return invocation{}, fmt.Errorf("error: unexpected desktop argument %q", arg)
			}
			m["name"] = arg
			continue
		}
		switch arg {
		case "--root":
			m["as_root"] = true
		case "--check":
			m["check"] = true
		case "--shared-audio":
			m["shared_audio"] = true
		default:
			flag, value, attached := strings.Cut(arg, "=")
			if flag != "--user" && flag != "--min-free-mib" {
				return invocation{}, fmt.Errorf("error: unknown desktop option %q", arg)
			}
			if !attached {
				if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
					return invocation{}, fmt.Errorf("error: %s requires a value", flag)
				}
				i++
				value = args[i]
			}
			if flag == "--user" {
				m["user"] = value
			} else {
				n, err := strconv.Atoi(value)
				if err != nil {
					return invocation{}, errors.New("error: --min-free-mib requires an integer")
				}
				m["min_free_mib"] = n
			}
		}
	}
	if _, seen := m["name"]; !seen {
		return invocation{}, usage("desktop NAME [--check] [--shared-audio] [--user U | --root] [--min-free-mib N]")
	}
	if m["as_root"] == true && m["user"] != nil {
		return invocation{}, errors.New("error: --user and --root are mutually exclusive")
	}
	call := withArgs("desktop", m)
	call.pty, call.noInput = true, m["check"] == true
	return call, nil
}

type resultData struct {
	UID, PID, Entries, Copied                                  int
	Version, Installed, Rootfs, Converted, Image, Note         string
	User, Cloned, To, Stdout, Stderr, IP, Python, Kernel, Arch string
	JustUpdated                                                string `json:"just_updated"`
	Moved                                                      bool
	Killed                                                     []int
	Ports                                                      []struct {
		IP   string
		Port int
	}
	Containers      json.RawMessage
	ContainersBytes int64  `json:"containers_bytes"`
	ContainersDir   string `json:"containers_dir"`
	DaemonPID       int    `json:"daemon_pid"`
	DaemonUID       int    `json:"daemon_uid"`
	Capabilities    struct {
		MountNamespace bool `json:"mount_namespace"`
		BinfmtMisc     bool `json:"binfmt_misc"`
		SeccompMode    *int `json:"seccomp_mode"`
	}
}

func (a cli) printResult(call invocation, raw json.RawMessage) (int, error) {
	var d resultData
	if err := json.Unmarshal(raw, &d); err != nil {
		return 1, fmt.Errorf("invalid %s result: %w", call.Cmd, err)
	}
	w := a.out
	name, _ := call.Args["name"].(string)
	switch call.Cmd {
	case "ping":
		fmt.Fprintf(w, "daemon alive: uid=%d pid=%d (%s)\n", d.UID, d.PID, valueOr(d.Version, "?"))
		if d.JustUpdated != "" {
			fmt.Fprintf(w, "  ↑ updated from %s — welcome to %s!\n", d.JustUpdated, valueOr(d.Version, "the latest"))
		}
	case "info":
		printInfo(w, d)
	case "list", "stats":
		return 0, printContainers(w, call.Cmd, d.Containers)
	case "install":
		fmt.Fprintf(w, "installed '%s' -> %s\n", d.Installed, d.Rootfs)
	case "remove":
		fmt.Fprintf(w, "removed '%s'\n", name)
	case "convert":
		var src string
		if d.Image != "" {
			src = " (from " + d.Image + ")"
		}
		if d.Moved {
			fmt.Fprintf(w, "moved '%s'%s — renamed, no copy\n", d.Converted, src)
		} else {
			fmt.Fprintf(w, "converted '%s'%s — %d entries\n", d.Converted, src, d.Entries)
		}
	case "kill":
		if len(d.Killed) > 0 {
			pids := make([]string, 0, len(d.Killed))
			for _, pid := range d.Killed {
				pids = append(pids, strconv.Itoa(pid))
			}
			fmt.Fprintf(w, "stopped sessions of '%s': pids [%s]\n", name, strings.Join(pids, ", "))
		} else if d.Note != "" {
			fmt.Fprintln(w, d.Note)
		} else {
			fmt.Fprintf(w, "no running sessions of '%s'\n", name)
		}
	case "exec", "service":
		fmt.Fprint(w, d.Stdout)
		fmt.Fprint(a.err, d.Stderr)
		return guestExit(raw)
	case "clone":
		fmt.Fprintf(w, "cloned '%s' -> '%s' (%d entries)\n", call.Args["src"], d.Cloned, d.Entries)
	case "push":
		fmt.Fprintf(w, "pushed %d entrie(s) into '%s:%s'\n", d.Copied, name, d.To)
	case "pull":
		fmt.Fprintf(w, "pulled %d entrie(s) to %s\n", d.Copied, d.To)
	case "setuser":
		fmt.Fprintf(w, "container '%s' will now log in as '%s' by default\n", name, valueOr(d.User, "root"))
	case "ports":
		fmt.Fprintf(w, "phone LAN IP: %s\n", valueOr(d.IP, "unknown (wifi down?)"))
		if d.IP != "" {
			fmt.Fprintf(w, "from outside:  http://%s:<port>   (chroot binds 0.0.0.0)\n", d.IP)
		}
		fmt.Fprintf(w, "%d listening TCP socket(s):\n", len(d.Ports))
		for _, p := range d.Ports {
			fmt.Fprintf(w, "  %s:%d\n", p.IP, p.Port)
		}
	}
	return 0, nil
}

func valueOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func human(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	f := float64(n)
	for _, unit := range []string{"KiB", "MiB", "GiB", "TiB"} {
		f /= 1024
		if f < 1024 || unit == "TiB" {
			return fmt.Sprintf("%.1f %s", f, unit)
		}
	}
	panic("unreachable size unit")
}

func printInfo(w io.Writer, d resultData) {
	caps := d.Capabilities
	seccomp := "unknown"
	if caps.SeccompMode != nil {
		n := *caps.SeccompMode
		seccomp = valueOr(map[int]string{0: "none (unfiltered — good)", 1: "strict", 2: "filtered"}[n], fmt.Sprintf("mode %d", n))
	}
	var count int
	_ = json.Unmarshal(d.Containers, &count)
	fmt.Fprintf(w, "apatch-chroot info\n  daemon:      pid %d (uid %d)\n", d.DaemonPID, d.DaemonUID)
	fmt.Fprintf(w, "  python:      %s\n  kernel:      %s\n  arch:        %s\n", d.Python, d.Kernel, d.Arch)
	fmt.Fprintf(w, "  containers:  %d (%s)\n  store:       %s\n  capabilities:\n", count, human(d.ContainersBytes), d.ContainersDir)
	mount, binfmt := "NO", "no"
	if caps.MountNamespace {
		mount = "yes"
	}
	if caps.BinfmtMisc {
		binfmt = "yes"
	}
	fmt.Fprintf(w, "    mount namespace:   %s\n    binfmt_misc:       %s (for --box64)\n    seccomp:           %s\n", mount, binfmt, seccomp)
}

func printContainers(w io.Writer, cmd string, raw json.RawMessage) error {
	var rows []struct {
		Name, Image string
		Size        int64  `json:"size_bytes"`
		Sessions    int    `json:"running_sessions"`
		DefaultUser string `json:"default_user"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return fmt.Errorf("invalid container list: %w", err)
	}
	if len(rows) == 0 {
		msg := "no containers installed"
		if cmd == "stats" {
			msg += "."
		}
		fmt.Fprintln(w, msg)
		return nil
	}
	if cmd == "list" {
		longest := 0
		for _, c := range rows {
			longest = max(longest, len([]rune(c.Name)))
		}
		for _, c := range rows {
			fmt.Fprintf(w, "  %-*s  %-30s  %8.1f MB\n", longest, c.Name, valueOr(c.Image, "(unknown)"), float64(c.Size)/(1024*1024))
		}
		return nil
	}
	fmt.Fprintf(w, "%-16s%10s  %8s  %-10sIMAGE\n", "NAME", "SIZE", "SESSIONS", "USER")
	var total int64
	for _, c := range rows {
		total += c.Size
		image := []rune(valueOr(c.Image, "-"))
		if len(image) > 28 {
			image = append(image[:27], '…')
		}
		fmt.Fprintf(w, "%-16s%10s  %8d  %-10s%s\n", c.Name, human(c.Size), c.Sessions, valueOr(c.DefaultUser, "root"), string(image))
	}
	fmt.Fprintf(w, "%-16s%10s\n", "TOTAL", human(total))
	return nil
}
