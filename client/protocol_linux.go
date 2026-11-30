package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const (
	termuxPrefix = "/data/data/com.termux/files/usr"
	brokerSocket = termuxPrefix + "/tmp/apatch-chroot-broker.sock"
	dataFrame    = 1
	controlFrame = 2
	maxPTYFrame  = 1 << 20
	// exec captures stdout and stderr in one legacy control frame.
	maxControlFrame = 64 << 20
)

type request struct {
	Cmd  string         `json:"cmd"`
	Args map[string]any `json:"args,omitempty"`
}

type control struct {
	OK     *bool           `json:"ok"`
	Data   json.RawMessage `json:"data"`
	Error  string          `json:"error"`
	Phase  *string         `json:"phase"`
	Detail string          `json:"detail"`
}

func (m control) result() error {
	if m.OK == nil {
		return errors.New("invalid control frame: no result")
	}
	if !*m.OK {
		if m.Error == "" {
			return errors.New("daemon returned an unspecified error")
		}
		return errors.New(m.Error)
	}
	return nil
}

// The core accepts an unframed JSON line, then raw stdin for an acknowledged
// PTY. Responses are always framed except for an old broker's no-core error.
func readFrame(r *bufio.Reader) ([]byte, control, error) {
	var msg control
	typ, err := r.ReadByte()
	if err != nil {
		return nil, msg, err
	}
	switch typ {
	case dataFrame:
		var size [4]byte
		if _, err := io.ReadFull(r, size[:]); err != nil {
			return nil, msg, err
		}
		n := binary.BigEndian.Uint32(size[:])
		if n > maxPTYFrame {
			return nil, msg, fmt.Errorf("PTY frame exceeds %d bytes", maxPTYFrame)
		}
		b := make([]byte, n)
		_, err := io.ReadFull(r, b)
		return b, msg, err
	case controlFrame, '{':
		var line []byte
		if typ == '{' {
			line = append(line, typ)
		}
		for {
			part, err := r.ReadSlice('\n')
			if len(line)+len(part) > maxControlFrame {
				return nil, msg, fmt.Errorf("control frame exceeds %d bytes", maxControlFrame)
			}
			line = append(line, part...)
			if errors.Is(err, bufio.ErrBufferFull) {
				continue
			}
			if err != nil {
				return nil, msg, err
			}
			if err := json.Unmarshal(line, &msg); err != nil {
				return nil, msg, fmt.Errorf("invalid control frame: %w", err)
			}
			if typ == '{' && (msg.OK == nil || *msg.OK || msg.Phase != nil) {
				return nil, msg, errors.New("unexpected unframed response")
			}
			return nil, msg, nil
		}
	default:
		return nil, msg, fmt.Errorf("unknown response frame 0x%02x", typ)
	}
}

type transport struct {
	paths       []string
	wait        time.Duration
	startBroker func() error
}

func spawnBroker() error {
	// A broker launched by su would not run in Termux's app context.
	if os.Geteuid() == 0 {
		return errors.New("auto-start needs a regular Termux shell (not su)")
	}
	cmd := exec.Command(termuxPrefix+"/bin/python3", termuxPrefix+"/lib/apatch-chroot/broker.py")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

type unavailable struct{ cause, launch error }

func (e *unavailable) Error() string {
	s := fmt.Sprintf("could not reach the daemon socket: %v. If Android just booted, wait for Termux storage to unlock and try again", e.cause)
	if e.launch != nil {
		s += fmt.Sprintf(" (could not start broker: %v)", e.launch)
	}
	return s
}

func (t transport) connect(ctx context.Context) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, t.wait)
	defer cancel()
	var first, launch error
	dialer := net.Dialer{Timeout: 500 * time.Millisecond}
	started := false
	for {
		for i, path := range t.paths {
			c, err := dialer.DialContext(ctx, "unix", path)
			if err == nil {
				return c, nil
			}
			if i == 0 {
				first = err
			}
		}
		if !started && ctx.Err() == nil && t.startBroker != nil {
			started = true
			launch = t.startBroker()
		}
		select {
		case <-ctx.Done():
			return nil, &unavailable{first, launch}
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (a cli) exchange(ctx context.Context, call invocation) (int, error) {
	conn, err := a.transport.connect(ctx)
	if err != nil {
		return 1, err
	}
	defer conn.Close()
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()
	// Never retry after a request may have reached the core: install, convert,
	// remove and a session start are not necessarily idempotent.
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := json.NewEncoder(conn).Encode(call.request); err != nil {
		return 1, fmt.Errorf("send %s: %w", call.Cmd, err)
	}
	_ = conn.SetWriteDeadline(time.Time{})
	r := bufio.NewReader(conn)
	if call.pty {
		return a.session(ctx, conn, r, call)
	}
	for {
		data, msg, err := readFrame(r)
		if err != nil {
			return 1, fmt.Errorf("waiting for %s result: %w", call.Cmd, err)
		}
		if data != nil {
			continue
		}
		if msg.Phase != nil {
			fmt.Fprintf(a.err, "  [%s] %s\n", *msg.Phase, msg.Detail)
			continue
		}
		if err := msg.result(); err != nil {
			return 1, err
		}
		return a.printResult(call, msg.Data)
	}
}

func (a cli) session(ctx context.Context, conn net.Conn, r *bufio.Reader, call invocation) (int, error) {
	_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	data, msg, err := readFrame(r)
	if err != nil {
		return 1, fmt.Errorf("starting %s session: %w", call.Cmd, err)
	}
	if data != nil {
		return 1, errors.New("received PTY output before the session acknowledgement")
	}
	if err := msg.result(); err != nil {
		return 1, err
	}
	var ack struct{ PID int }
	if err := json.Unmarshal(msg.Data, &ack); err != nil || ack.PID < 1 {
		return 1, errors.New("invalid session acknowledgement: missing child PID")
	}
	_ = conn.SetReadDeadline(time.Time{}) // interactive sessions have no idle timeout
	if !call.noInput && a.in != nil {
		restore, err := rawTerminal(a.in)
		if err != nil {
			return 1, fmt.Errorf("prepare terminal: %w", err)
		}
		defer restore()
		stopInput := relayInput(ctx, conn, a.in)
		defer stopInput()
	}
	for {
		data, msg, err := readFrame(r)
		if err != nil {
			return 1, fmt.Errorf("%s session ended without an exit status: %w", call.Cmd, err)
		}
		if data != nil {
			if _, err := a.out.Write(data); err != nil {
				return 1, fmt.Errorf("write PTY output: %w", err)
			}
			continue
		}
		if err := msg.result(); err != nil {
			return 1, err
		}
		return guestExit(msg.Data)
	}
}

func guestExit(raw json.RawMessage) (int, error) {
	var result struct{ Exit *int }
	if err := json.Unmarshal(raw, &result); err != nil || result.Exit == nil {
		return 1, errors.New("invalid guest exit status")
	}
	if code := *result.Exit; code < 0 {
		// Python waitstatus_to_exitcode returns -signal for signalled children.
		return (128 - code) & 255, nil
	} else {
		return code & 255, nil
	}
}
