package main

import (
	"context"
	"errors"
	"net"
	"os"
	"syscall"
	"time"
	"unsafe"
)

func ioctl(fd, req uintptr, arg unsafe.Pointer) error {
	for {
		_, _, err := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
		if err == syscall.EINTR {
			continue
		}
		if err != 0 {
			return err
		}
		return nil
	}
}

func rawTerminal(f *os.File) (func(), error) {
	fd := f.Fd()
	var old syscall.Termios
	if err := ioctl(fd, syscall.TCGETS, unsafe.Pointer(&old)); err != nil {
		if errors.Is(err, syscall.ENOTTY) {
			return func() {}, nil // pipes and redirected stdin aren't terminals
		}
		return nil, err
	}
	raw := old
	raw.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP | syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	raw.Oflag &^= syscall.OPOST
	raw.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	raw.Cflag &^= syscall.CSIZE | syscall.PARENB
	raw.Cflag |= syscall.CS8
	raw.Cc[syscall.VMIN], raw.Cc[syscall.VTIME] = 1, 0
	if err := ioctl(fd, syscall.TCSETS, unsafe.Pointer(&raw)); err != nil {
		return nil, err
	}
	return func() { _ = ioctl(fd, syscall.TCSETS, unsafe.Pointer(&old)) }, nil
}

// Poll before reading the inherited fd. Changing its nonblocking flags would
// also affect the caller's shell; an uncancellable io.Copy could steal input
// once the session ends. Linux ppoll works on the supported arm64 and test hosts.
func relayInput(ctx context.Context, conn net.Conn, in *os.File) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	fd := in.Fd()
	go func() {
		defer close(done)
		var pfd = struct {
			fd      int32
			events  int16
			revents int16
		}{fd: int32(fd), events: 1} // POLLIN (also wake for hangup/EOF)
		b := make([]byte, 4096)
		for ctx.Err() == nil {
			timeout := syscall.NsecToTimespec((100 * time.Millisecond).Nanoseconds())
			n, _, pollErr := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&pfd)), 1, uintptr(unsafe.Pointer(&timeout)), 0, 0, 0)
			if (n == 0 && pollErr == 0) || pollErr == syscall.EINTR {
				continue
			}
			if pollErr != 0 || ctx.Err() != nil {
				return
			}
			read, err := in.Read(b)
			if read > 0 {
				if _, err := conn.Write(b[:read]); err != nil {
					return
				}
			}
			if err != nil || read == 0 {
				// Do not half-close: the v0.5.x core treats socket EOF as a
				// disconnect, not as an EOF character for the guest's PTY.
				return
			}
		}
	}()
	return func() {
		cancel()
		_ = conn.SetWriteDeadline(time.Now())
		<-done
	}
}

func terminalWidth(files ...*os.File) (int, bool) {
	var colored bool
	for i, f := range files {
		if f == nil {
			continue
		}
		if i == 0 {
			var t syscall.Termios
			colored = ioctl(f.Fd(), syscall.TCGETS, unsafe.Pointer(&t)) == nil
		}
		var ws struct{ row, col, x, y uint16 }
		if ioctl(f.Fd(), syscall.TIOCGWINSZ, unsafe.Pointer(&ws)) == nil && ws.col > 0 {
			return int(ws.col), colored
		}
	}
	return 0, colored
}
