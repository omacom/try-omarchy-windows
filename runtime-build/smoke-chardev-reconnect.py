#!/usr/bin/env python3
"""A refused reconnect must keep QEMU alive and able to reconnect."""
import argparse
from pathlib import Path
from queue import Queue
import socket
import subprocess
import threading


def check_reconnect(qemu):
    with socket.socket() as bridge:
        # Keep the port reserved while closing it to client connections.
        bridge.bind(("127.0.0.1", 0))
        bridge.settimeout(15)
        port = bridge.getsockname()[1]
        with subprocess.Popen(
            [str(qemu), "-machine", "none", "-nodefaults", "-display", "none",
             "-chardev", f"socket,id=bridge,host=127.0.0.1,port={port},reconnect-ms=100",
             "-qmp", "stdio"],
            stdin=subprocess.PIPE, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE,
            text=True,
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
                with peer:
                    vm.stdin.write('{"execute":"qmp_capabilities"}\n{"execute":"quit"}\n')
                    vm.stdin.flush()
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
