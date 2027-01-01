#!/usr/bin/env python3
"""Expose a stdio Codex app-server in the adjacent test container."""
import os
import socket
import sys
import threading

if sys.argv[1:] == ["--version"]:
    print(open("/opt/harness/version").read().strip())
    sys.exit()
if sys.argv[1:4] != ["app-server", "--listen", "stdio://"]:
    sys.exit("Only Codex stdio app-server is supported in this fixture")


def forward_input(sock):
    while chunk := os.read(0, 65536):
        sock.sendall(chunk)
    sock.shutdown(socket.SHUT_WR)


with socket.create_connection(("127.0.0.1", 19526)) as connection:
    threading.Thread(target=forward_input, args=(connection,), daemon=True).start()
    while data := connection.recv(65536):
        sys.stdout.buffer.write(data)
        sys.stdout.buffer.flush()
