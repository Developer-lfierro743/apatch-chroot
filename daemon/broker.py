#!/data/data/com.termux/files/usr/bin/python3
"""Unprivileged Termux broker. The CLI and APatch core dial separate sockets
in Termux's app storage; a CLI never dials a root-owned socket directly.
See docs/protocol.md. No privileged syscalls or guest operations occur here.
"""

from collections import deque
from contextlib import ExitStack, contextmanager, suppress
import fcntl
import os
import signal
import socket
import stat
import threading
import time

BROKER_SOCKET = "/data/data/com.termux/files/usr/tmp/apatch-chroot-broker.sock"
CORE_SOCKET = "/data/data/com.termux/files/usr/tmp/apatch-chroot-core.sock"
NO_CORE = b'\x02{"ok":false,"error":"core not connected (is the daemon running?)"}\n'


@contextmanager
def _broker_lock(path):
    fd = os.open(path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
    try:
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            yield False
        else:
            yield True
    finally:
        # Never unlink a flock file; a second process could lock a new inode.
        os.close(fd)


def _unlink_owned(path, inode):
    with suppress(FileNotFoundError):
        current = os.lstat(path)
        if (current.st_dev, current.st_ino) == inode:
            os.unlink(path)


@contextmanager
def _listen(path):
    # A pre-upgrade broker may be alive without our flock. Only replace a
    # socket confirmed stale; never unlink a regular file or a symlink.
    try:
        st = os.lstat(path)
    except FileNotFoundError:
        pass
    else:
        if not stat.S_ISSOCK(st.st_mode):
            raise FileExistsError(f"not a broker socket: {path}")
        with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as probe:
            probe.settimeout(0.25)
            try:
                probe.connect(path)
            except (ConnectionRefusedError, FileNotFoundError):
                _unlink_owned(path, (st.st_dev, st.st_ino))
            else:
                raise FileExistsError(f"broker socket already in use: {path}")
    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as sock:
        sock.bind(path)
        st = os.lstat(path)
        try:
            os.chmod(path, 0o666)
            sock.listen(16)
            sock.settimeout(0.5)
            yield sock
        finally:
            _unlink_owned(path, (st.st_dev, st.st_ino))


def _live_core(conn):
    # The core sends nothing before a request. EOF or a reset means this
    # parked connection died (e.g. the watchdog restarted the core).
    try:
        conn.recv(1, socket.MSG_PEEK | socket.MSG_DONTWAIT)
    except BlockingIOError:
        return True
    except OSError:
        pass
    return False


def _pipe(source, dest):
    try:
        while True:
            data = source.recv(65536)
            if not data:
                # Preserve the other direction: its final frame may still be
                # in flight. Only close both halves on a hard failure.
                with suppress(OSError):
                    dest.shutdown(socket.SHUT_WR)
                return
            dest.sendall(data)
    except OSError:
        for s in (source, dest):
            with suppress(OSError):
                s.shutdown(socket.SHUT_RDWR)


def _reject(conn):
    # Drain a queued request so close() does not reset the peer waiting for
    # the error. Bound the work even if the caller keeps streaming data.
    with suppress(OSError):
        conn.setblocking(False)
        for _ in range(16):
            try:
                if not conn.recv(65536):
                    break
            except BlockingIOError:
                break
        conn.settimeout(1.0)
        conn.sendall(NO_CORE)
        conn.shutdown(socket.SHUT_WR)


class Broker:
    def __init__(self, cli_path, core_path, wait=10.0):
        self.cli_path = cli_path
        self.core_path = core_path
        self.wait = wait
        self.queue = deque()
        self.cv = threading.Condition()
        self.stopping = threading.Event()

    def stop(self):
        self.stopping.set()

    def _take_core(self):
        end = time.monotonic() + self.wait
        while not self.stopping.is_set():
            with self.cv:
                if self.queue:
                    core = self.queue.popleft()
                else:
                    remaining = end - time.monotonic()
                    if remaining <= 0:
                        break
                    self.cv.wait(remaining)
                    continue
            if _live_core(core):
                return core
            core.close()
        return None

    def _handle_cli(self, conn):
        with conn:
            core = self._take_core()
            if core is None:
                _reject(conn)
                return
            with core:
                upstream = threading.Thread(target=_pipe, args=(conn, core), daemon=True)
                upstream.start()
                _pipe(core, conn)
                upstream.join()

    def _accept_core(self, listener):
        while not self.stopping.is_set():
            try:
                conn, _ = listener.accept()
            except socket.timeout:
                continue
            except OSError:
                return
            with self.cv:
                if self.stopping.is_set():
                    conn.close()
                    return
                # Bound stale relays if the core restarts several times
                # before the next CLI call drains the queue.
                if len(self.queue) >= 32:
                    self.queue.popleft().close()
                self.queue.append(conn)
                self.cv.notify()

    def serve(self):
        os.makedirs(os.path.dirname(self.cli_path), exist_ok=True)
        with _broker_lock(self.cli_path + ".lock") as acquired:
            if not acquired:
                return
            with ExitStack() as stack:
                cli_srv = stack.enter_context(_listen(self.cli_path))
                core_srv = stack.enter_context(_listen(self.core_path))
                print(f"broker listening: cli={self.cli_path} core={self.core_path} (uid={os.getuid()})", flush=True)
                threading.Thread(target=self._accept_core, args=(core_srv,), daemon=True).start()
                try:
                    while not self.stopping.is_set():
                        try:
                            conn, _ = cli_srv.accept()
                        except socket.timeout:
                            continue
                        threading.Thread(target=self._handle_cli, args=(conn,), daemon=True).start()
                finally:
                    self.stop()
                    with self.cv:
                        self.cv.notify_all()
                        while self.queue:
                            self.queue.popleft().close()


def main(cli_path=BROKER_SOCKET, core_path=CORE_SOCKET, wait=10.0):
    broker = Broker(cli_path, core_path, wait)
    for sig in (signal.SIGTERM, signal.SIGINT):
        signal.signal(sig, lambda *_: broker.stop())
    broker.serve()


if __name__ == "__main__":
    main()
