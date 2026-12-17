"""Exercise the two real services with isolated databases and loopback ports."""
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import tempfile
import time
from urllib.request import Request, urlopen
from urllib.error import HTTPError


def address():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return "127.0.0.1:%d" % sock.getsockname()[1]


def request(method, path, expected, body=None, token=None, admin=False):
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    if admin:
        headers["X-Admin-Key"] = env["ADMIN_KEY"]
    data = json.dumps(body).encode() if body is not None else None
    req = Request("http://" + env["HTTP_ADDR"] + "/api/" + path, data, headers, method=method)
    try:
        response = urlopen(req, timeout=4)
    except HTTPError as exc:
        response = exc
    with response:
        result = json.load(response)
        if response.status != expected:
            raise RuntimeError((path, response.status, result))
        print("PASS", method, path, expected)
        return result


def start(name):
    proc = subprocess.Popen([str(root / name)], env=env, stdout=subprocess.DEVNULL)
    processes.append(proc)
    host, port = env["HTTP_ADDR" if name == "backend" else "CATALOG_ADDR"].split(":")
    for _ in range(100):
        if proc.poll() is not None:
            raise RuntimeError(name + " exited")
        try:
            with socket.create_connection((host, int(port)), timeout=0.1):
                return proc
        except OSError:
            time.sleep(0.05)
    raise RuntimeError(name + " failed to start")


def stop(proc):
    proc.terminate()
    proc.wait(timeout=5)


def check():
    catalog = start("catalog")
    backend = start("backend")
    request("GET", "health", 200)
    alice = dict(username="alice", password="example-alice")
    bob = dict(username="bob", password="example-bob")
    for user in [alice, bob]:
        request("POST", "auth/register", 201, user)
    request("POST", "auth/register", 409, alice)
    request("POST", "auth/login", 401, dict(username="alice", password="wrong-password"))
    token = request("POST", "auth/login", 200, alice)["token"]
    other = request("POST", "auth/login", 200, bob)["token"]
    assert request("POST", "auth/login", 200, alice)["token"] != token
    request("GET", "library", 401)
    request("GET", "library", 401, token="invalid")
    assert len(request("GET", "manga", 200)["items"]) == 30
    assert request("GET", "manga?q=piece", 200)["items"][0]["id"] == "one-piece"
    assert request("GET", "manga?q=zzzzz", 200)["items"] == []
    request("GET", "manga/missing", 404)
    item = {"manga_id": "one-piece"}
    request("POST", "library", 201, item, token)
    request("POST", "library", 409, item, token)
    path = "library/one-piece/progress"
    request("PUT", path, 400, {"current_chapter": 101}, token)
    request("PUT", path, 404, {"current_chapter": 1}, other)
    assert request("GET", "library", 200, token=other)["items"] == []
    assert request("PUT", path, 200, {"current_chapter": 12, "status": "reading"}, token)["version"] == 2
    release = "admin/manga/one-piece/release"
    request("POST", release, 403, {"chapter": 101})
    request("POST", release, 200, {"chapter": 101}, admin=True)
    request("POST", release, 400, {"chapter": 101}, admin=True)
    stop(catalog)
    request("GET", "manga?q=piece", 503)
    stop(backend)
    start("catalog")
    start("backend")
    token = request("POST", "auth/login", 200, alice)["token"]
    assert request("GET", "library", 200, token=token)["items"][0]["current_chapter"] == 12
    assert request("GET", "manga/one-piece", 200)["total_chapters"] == 101
    print("PASS persistence and integration")


with tempfile.TemporaryDirectory() as folder:
    root = Path(folder)
    env = dict(os.environ, JWT_SECRET=secrets.token_hex(32), ADMIN_KEY=secrets.token_hex(32),
               APP_DB=str(root / "app.db"), CATALOG_DB=str(root / "catalog.db"),
               HTTP_ADDR=address(), CATALOG_ADDR=address(), GIN_MODE="release")
    subprocess.run(["go", "build", "-o", folder + "/", "./cmd/backend", "./cmd/catalog"], check=True)
    processes = []
    try:
        check()
    finally:
        for process in processes:
            if process.poll() is None:
                stop(process)
