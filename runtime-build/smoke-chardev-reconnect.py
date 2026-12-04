#!/usr/bin/env python3
"""A refused reconnect must keep QEMU alive and able to reconnect."""
import argparse
import json
import os
from pathlib import Path
from queue import Queue
import socket
import subprocess
import threading


def check_reconnect(qemu):
    with socket.socket() as control_port:
        control_port.bind(("127.0.0.1", 0))
        address = control_port.getsockname()

    with socket.socket() as bridge:
        # Keep the port reserved while closing it to client connections.
        bridge.bind(("127.0.0.1", 0))
        bridge.settimeout(15)
        port = bridge.getsockname()[1]
        environment = os.environ.copy()
        display = "none"
        if os.name == "nt":
            # Match the installed runtime with no MSYS2 DLLs on PATH, while
            # still initializing SDL without opening a window on the runner.
            environment["PATH"] = str(Path(environment["SystemRoot"]) / "System32")
            environment["SDL_VIDEODRIVER"] = "dummy"
            display = "sdl,gl=off"
        with subprocess.Popen(
            [str(qemu), "-machine", "none", "-nodefaults", "-display", display,
             "-chardev", f"socket,id=bridge,host=127.0.0.1,port={port},reconnect-ms=100",
             "-qmp", f"tcp:{address[0]}:{address[1]},server=on,wait=off"],
            stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE,
            text=True, env=environment,
        ) as vm:
            lines = Queue()

            def read_errors():
                for line in vm.stderr:
                    lines.put(line.strip())
                lines.put(None)

            reader = threading.Thread(target=read_errors, daemon=True)
            reader.start()
            try:
                while True:
                    message = lines.get(timeout=15)
                    if message is None:
                        raise RuntimeError(f"QEMU exited during reconnect: {vm.poll()}")
                    if "Unable to connect character device bridge:" in message:
                        break
                bridge.listen()
                peer, _ = bridge.accept()
                with peer, socket.create_connection(address, timeout=15) as control:
                    with control.makefile("rb") as replies:
                        if "QMP" not in json.loads(replies.readline()):
                            raise RuntimeError("missing QMP greeting")
                        control.sendall(b'{"execute":"qmp_capabilities"}\n')
                        if "return" not in json.loads(replies.readline()):
                            raise RuntimeError("QMP capability negotiation failed")
                        control.sendall(b'{"execute":"quit"}\n')
                        if vm.wait(timeout=15) != 0:
                            raise RuntimeError(f"QEMU quit with {vm.returncode}")
            finally:
                if vm.poll() is None:
                    vm.kill()
                vm.wait()
                reader.join()
    print("ok - QEMU survived a refused TCP reconnect and connected again")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("qemu", type=Path)
    check_reconnect(parser.parse_args().qemu.resolve())
