package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func socketDir(t *testing.T) string {
	t.Helper()
	// sockaddr_un is short. Avoid long test names in this directory's path.
	dir, err := os.MkdirTemp("", "ac-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func fixture(t *testing.T, handler func(*net.UnixConn) error) string {
	t.Helper()
	path := filepath.Join(socketDir(t), "cli")
	srv, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		c, err := srv.AcceptUnix()
		if err == nil {
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(3 * time.Second))
			err = handler(c)
		}
		done <- err
	}()
	t.Cleanup(func() {
		_ = srv.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(4 * time.Second):
			t.Error("fixture did not finish")
		}
	})
	return path
}

func invoke(t *testing.T, path string, in *os.File, args ...string) (int, string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var out, stderr bytes.Buffer
	a := cli{in: in, out: &out, err: &stderr, transport: transport{paths: []string{path}, wait: time.Second}}
	code := a.run(ctx, args)
	return code, out.String(), stderr.String()
}

func sendControl(w io.Writer, json string) error {
	_, err := io.WriteString(w, "\x02"+json+"\n")
	return err
}

func sendPTY(w io.Writer, payload []byte) error {
	var hdr = [5]byte{dataFrame}
	binary.BigEndian.PutUint32(hdr[1:], uint32(len(payload)))
	_, err := w.Write(append(hdr[:], payload...))
	return err
}

func TestSessionWaitsForAckAndKeepsReadingAfterStdinEOF(t *testing.T) {
	const typed = "exit 37\n"
	in, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	_, _ = io.WriteString(writer, typed)
	_ = writer.Close()
	payload := []byte{'o', 'k', 1, 2, 0, '\n'}
	path := fixture(t, func(c *net.UnixConn) error {
		r := bufio.NewReader(c)
		line, err := r.ReadBytes('\n')
		if err != nil {
			return err
		}
		var req struct {
			Cmd  string
			Args struct {
				Command []string
				Name    string
			}
		}
		if err := json.Unmarshal(line, &req); err != nil {
			return err
		}
		if req.Cmd != "run" || req.Args.Name != "ubuntu" || !reflect.DeepEqual(req.Args.Command, []string{"/bin/bash", "-l"}) {
			return fmt.Errorf("wrong login request: %s", line)
		}
		_ = c.SetReadDeadline(time.Now().Add(60 * time.Millisecond))
		var nerr net.Error
		if _, err := r.Peek(1); !errors.As(err, &nerr) || !nerr.Timeout() {
			return fmt.Errorf("stdin forwarded before ack: %v", err)
		}
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		// Fragment the header and JSON across separate writes.
		for _, part := range []string{"\x02", `{"ok":true,`, `"data":{"pid":42}}`, "\n"} {
			if _, err := io.WriteString(c, part); err != nil {
				return err
			}
		}
		input := make([]byte, len(typed))
		if _, err := io.ReadFull(r, input); err != nil || string(input) != typed {
			return fmt.Errorf("guest stdin: %q, %v", input, err)
		}
		// EOF on the local pipe must NOT disconnect the session or lose output.
		_ = c.SetReadDeadline(time.Now().Add(60 * time.Millisecond))
		if _, err := r.Peek(1); !errors.As(err, &nerr) || !nerr.Timeout() {
			return fmt.Errorf("socket closed at stdin EOF: %v", err)
		}
		if err := sendPTY(c, payload); err != nil {
			return err
		}
		return sendControl(c, `{"ok":true,"data":{"exit":37}}`)
	})
	if code, out, stderr := invoke(t, path, in, "login", "ubuntu"); code != 37 || out != string(payload) || stderr != "" {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
	}
}

func TestMidRequestSocketResetIsReportedWithoutRetry(t *testing.T) {
	path := fixture(t, func(c *net.UnixConn) error {
		// Linux resets a Unix socket when the peer closes with unread data.
		// Read one byte to guarantee the client request is in the buffer first.
		_, err := io.ReadFull(c, make([]byte, 1))
		return err
	})
	code, out, stderr := invoke(t, path, nil, "login", "ubuntu")
	if code != 1 || out != "" || !strings.Contains(stderr, "connection reset by peer") || !strings.Contains(stderr, "apatch-chroot ping") {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
	}
}

func TestLegacyBrokerUnframedErrorIsReadable(t *testing.T) {
	path := fixture(t, func(c *net.UnixConn) error {
		if _, err := bufio.NewReader(c).ReadString('\n'); err != nil {
			return err
		}
		_, err := io.WriteString(c, "{\"ok\":false,\"error\":\"core not connected\"}\n")
		return err
	})
	if code, _, stderr := invoke(t, path, nil, "login", "ubuntu"); code != 1 || !strings.Contains(stderr, "core not connected") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func openTestPTY(t *testing.T) *os.File {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("local devpts not available: %v", err)
	}
	t.Cleanup(func() { _ = master.Close() })
	var unlock int32
	if err := ioctl(master.Fd(), syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		t.Fatal(err)
	}
	var n uint32
	if err := ioctl(master.Fd(), syscall.TIOCGPTN, unsafe.Pointer(&n)); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestPTYHangupRestoresTerminalAndFails(t *testing.T) {
	term := openTestPTY(t)
	var before, after syscall.Termios
	if err := ioctl(term.Fd(), syscall.TCGETS, unsafe.Pointer(&before)); err != nil {
		t.Fatal(err)
	}
	path := fixture(t, func(c *net.UnixConn) error {
		if _, err := bufio.NewReader(c).ReadString('\n'); err != nil {
			return err
		}
		return sendControl(c, `{"ok":true,"data":{"pid":4}}`)
	})
	code, _, stderr := invoke(t, path, term, "login", "ubuntu")
	if code != 1 || !strings.Contains(stderr, "without an exit status") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	if err := ioctl(term.Fd(), syscall.TCGETS, unsafe.Pointer(&after)); err != nil || before != after {
		t.Fatalf("terminal state not restored: %v", err)
	}
}

func TestUntrustedFrameLengthIsRejected(t *testing.T) {
	_, _, err := readFrame(bufio.NewReader(bytes.NewReader([]byte{1, 0xff, 0xff, 0xff, 0xff})))
	if err == nil || !strings.Contains(err.Error(), "PTY frame exceeds") {
		t.Fatalf("error = %v", err)
	}
}

func TestCLIWithPythonBrokerAndCore(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python is required for the broker/core integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dir := socketDir(t)
	cliPath, corePath := filepath.Join(dir, "cli"), filepath.Join(dir, "core")
	broker := exec.CommandContext(ctx, python, "-c",
		`import broker, sys; broker.main(*sys.argv[1:], wait=0.4)`, cliPath, corePath)
	broker.Dir = "../daemon"
	broker.Stderr = os.Stderr
	if err := broker.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = broker.Process.Signal(syscall.SIGTERM)
		_ = broker.Wait()
	}()
	for {
		if _, err := os.Stat(corePath); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("broker failed to start")
		case <-time.After(10 * time.Millisecond):
		}
	}
	code, _, stderr := invoke(t, cliPath, nil, "ping")
	if code != 1 || !strings.Contains(stderr, "core not connected") {
		t.Fatalf("no-core error: code=%d stderr=%q", code, stderr)
	}
	core := exec.CommandContext(ctx, python, "-c", `
import daemon, daemon_cmds, os, pty, socket, sys, termios

# Replace only the privileged launch with a local child. The real dispatcher,
# broker and core PTY relay still carry this session; no mounts or guest writes.
def local_run(args, conn):
    master, slave = pty.openpty()
    try:
        attrs = termios.tcgetattr(slave)
        attrs[3] &= ~termios.ECHO
        termios.tcsetattr(slave, termios.TCSANOW, attrs)
        pid = os.posix_spawn("/bin/sh", ["sh", "-c", 'read -r word; printf "guest:%s\\n" "$word"; exit 29'], os.environ,
            file_actions=[(os.POSIX_SPAWN_DUP2, slave, fd) for fd in (0, 1, 2)] + [(os.POSIX_SPAWN_CLOSE, slave)])
    finally:
        os.close(slave)
    with os.fdopen(master, "rb", buffering=0):
        daemon._send(conn, {"ok": True, "data": {"pid": pid}})
        def send_pty(data):
            conn.sendall(b"\x01" + len(data).to_bytes(4, "big") + data)
        daemon_cmds._relay_pty(conn, master, pid, send_pty, lambda m: daemon._send(conn, m))

daemon_cmds.run_container = local_run
daemon.STATE_DIR = sys.argv[2]
for _ in range(2):
    with socket.socket(socket.AF_UNIX) as s:
        s.connect(sys.argv[1])
        daemon.serve(s)
`, corePath, dir)
	core.Dir = "../daemon"
	core.Stderr = os.Stderr
	if err := core.Start(); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := invoke(t, cliPath, nil, "ping")
	if code != 0 || !strings.Contains(out, fmt.Sprintf("pid=%d", core.Process.Pid)) || stderr != "" {
		cancel()
		t.Errorf("ping: code=%d out=%q stderr=%q", code, out, stderr)
	}
	in, writer, err := os.Pipe()
	if err != nil {
		cancel()
		_ = core.Wait()
		t.Fatal(err)
	}
	defer in.Close()
	_, _ = io.WriteString(writer, "hello\n")
	_ = writer.Close()
	if code, out, stderr := invoke(t, cliPath, in, "login", "ubuntu"); code != 29 || out != "guest:hello\r\n" || stderr != "" {
		cancel()
		t.Errorf("login fixture: code=%d out=%q stderr=%q", code, out, stderr)
	}
	if err := core.Wait(); err != nil {
		t.Error(err)
	}
}
