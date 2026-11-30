package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"reflect"
	"strings"
	"testing"
)

func TestCLICommandSurface(t *testing.T) {
	for _, tt := range []struct {
		args []string
		cmd  string
		wire string
	}{
		{[]string{"ping"}, "ping", `null`}, {[]string{"info"}, "info", `null`},
		{[]string{"stats"}, "stats", `null`}, {[]string{"list"}, "list", `null`},
		{[]string{"ports"}, "ports", `null`}, {[]string{"update"}, "check-update", `null`},
		{[]string{"check-update"}, "check-update", `null`}, {[]string{"self-update"}, "self-update", `null`},
		{[]string{"install", "ubuntu:24.04", "test"}, "install", `{"image":"ubuntu:24.04","name":"test"}`},
		{[]string{"remove", "test"}, "remove", `{"name":"test"}`},
		{[]string{"convert", "--move", "ubuntu", "test"}, "convert", `{"name":"ubuntu","as_name":"test","move":true}`},
		{[]string{"kill", "test"}, "kill", `{"name":"test"}`},
		{[]string{"clone", "ubuntu", "test"}, "clone", `{"src":"ubuntu","dst":"test"}`},
		{[]string{"push", "test", "foo", "/bar"}, "push", `{"name":"test","src":"foo","dest":"/bar"}`},
		{[]string{"pull", "test", "/foo", "bar"}, "pull", `{"name":"test","src":"/foo","dest":"bar"}`},
		{[]string{"service", "test", "list-units"}, "service", `{"name":"test","unit":null,"verb":"list-units"}`},
		{[]string{"setuser", "test"}, "setuser", `{"name":"test","user":"root"}`},
		{[]string{"desktop", "ubuntu", "--user=luis", "--shared-audio", "--min-free-mib", "512", "--check"}, "desktop",
			`{"name":"ubuntu","user":"luis","as_root":false,"check":true,"shared_audio":true,"min_free_mib":512}`},
		{[]string{"run", "ubuntu"}, "run", `{"name":"ubuntu","command":["/bin/bash","-l"],"as_root":false,"hardened":true,"keep_sysadmin":false,"shared_audio":false,"shared_display":false,"shared_storage":false,"use_box64":false,"use_init":false,"user":null}`},
		{[]string{"exec", "ubuntu", "--box64", "--init", "--root", "--no-harden", "--keep-sysadmin", "--shared-x11", "--shared-sound", "--shared-storage", "--user", "luis", "--", "foo", "--root", "--help", "--user"}, "exec", `{"name":"ubuntu","command":["foo","--root","--help","--user"],"as_root":true,"hardened":false,"keep_sysadmin":true,"shared_audio":true,"shared_display":true,"shared_storage":true,"use_box64":true,"use_init":true,"user":"luis"}`},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			call, err := parseCommand(tt.args)
			if err != nil || call.Cmd != tt.cmd {
				t.Fatalf("request = %+v (%v)", call, err)
			}
			got, _ := json.Marshal(call.Args)
			var g, w any
			_ = json.Unmarshal(got, &g)
			if err := json.Unmarshal([]byte(tt.wire), &w); err != nil || !reflect.DeepEqual(g, w) {
				t.Fatalf("got %s, want %s (%v)", got, tt.wire, err)
			}
		})
	}
}

func TestCommandHelpTopicsAndGuestHelp(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{nil, "Commands:"}, {[]string{"--help", "--page", "2"}, "--keep-sysadmin"},
		{[]string{"help", "storage"}, "Usage:"}, {[]string{"help", "display"}, "Usage:"},
		{[]string{"desktop", "--help"}, "--min-free-mib"}, {[]string{"update", "--help"}, "check-update"},
		{[]string{"run", "ubuntu", "--", "bash", "--help"}, ""},
	} {
		t.Run(fmt.Sprint(tt.args), func(t *testing.T) {
			var errOut bytes.Buffer
			a := cli{err: &errOut, width: 42}
			if got := a.showHelp(tt.args); got != (tt.want != "") || !strings.Contains(errOut.String(), tt.want) {
				t.Fatalf("rendered=%t output=%q", got, errOut.String())
			}
		})
	}
}

func TestBadArgumentsFailBeforeConnecting(t *testing.T) {
	for _, args := range [][]string{{"remove", "ubuntu", "typo"}, {"exec", "ubuntu", "--"}, {"run", "ubuntu", "--user"}, {"desktop", "ubuntu", "--user", "luis", "--root"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var stderr bytes.Buffer
			a := cli{err: &stderr}
			if got := a.run(context.Background(), args); got != 2 || stderr.Len() == 0 {
				t.Fatalf("status=%d stderr=%q", got, stderr.String())
			}
		})
	}
}

func TestInstallProgressAndExecExit(t *testing.T) {
	for _, tt := range []struct {
		args           []string
		frames         []string
		status         int
		stdout, stderr string
	}{
		{[]string{"install", "ubuntu"}, []string{`{"phase":"layer","detail":"1/2"}`, `{"ok":true,"data":{"installed":"ubuntu","rootfs":"/data/apatch-chroot/containers/ubuntu/rootfs"}}`}, 0, "installed 'ubuntu' -> /data/apatch-chroot/containers/ubuntu/rootfs\n", "  [layer] 1/2\n"},
		{[]string{"exec", "ubuntu", "--", "/bin/false"}, []string{`{"ok":true,"data":{"stdout":"text\n","stderr":"err\n","exit":-15}}`}, 143, "text\n", "err\n"},
		{[]string{"ports"}, []string{`{"ok":true,"data":{"ip":"192.0.2.1","ports":[{"ip":"0.0.0.0","port":8080}]}}`}, 0, "phone LAN IP: 192.0.2.1\nfrom outside:  http://192.0.2.1:<port>   (chroot binds 0.0.0.0)\n1 listening TCP socket(s):\n  0.0.0.0:8080\n", ""},
	} {
		t.Run(tt.args[0], func(t *testing.T) {
			path := fixture(t, func(c *net.UnixConn) error {
				if _, err := bufio.NewReader(c).ReadBytes('\n'); err != nil {
					return err
				}
				for _, frame := range tt.frames {
					if err := sendControl(c, frame); err != nil {
						return err
					}
				}
				return nil
			})
			if status, out, errOut := invoke(t, path, nil, tt.args...); status != tt.status || out != tt.stdout || errOut != tt.stderr {
				t.Fatalf("status=%d out=%q stderr=%q", status, out, errOut)
			}
		})
	}
}
