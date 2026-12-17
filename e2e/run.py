#!/usr/bin/env python3
"""End-to-end test: feed -> SpoonGirl profile -> torrent, on disposable containers.

Uses FreshRSS 1.30.4, Gardarr 1.3.1 and qBittorrent with synthetic data.
All credentials are random and live only for the run.

    docker build -t scout:dev . && python3 e2e/run.py
    E2E_KEEP=1 python3 e2e/run.py     # leave the stack up to look at it
"""

import base64
import datetime
import hashlib
import http.cookiejar
import json
import os
import re
import secrets
import shutil
import struct
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid
from pathlib import Path

HERE = Path(__file__).resolve().parent
STATE = HERE / ".state"
COMPOSE = ["docker", "compose", "-f", str(HERE / "compose.yaml")]
SCOUT = f"http://127.0.0.1:{os.environ.get('E2E_SCOUT_PORT', '18080')}"
GARDARR = f"http://127.0.0.1:{os.environ.get('E2E_GARDARR_PORT', '13200')}"
# qBittorrent takes ownership of its bind mount, so it runs as the invoking user:
# otherwise the next run cannot remove the directory on Linux.
ENV = dict(os.environ, E2E_ENCRYPTION_KEY=base64.b64encode(os.urandom(32)).decode(),
           E2E_UID=str(os.getuid()), E2E_GID=str(os.getgid()))


def compose(*args, stdin=None):
    result = subprocess.run(COMPOSE + list(args), env=ENV, input=stdin, capture_output=True, text=True)
    if result.returncode:
        sys.exit(f"compose {' '.join(args[:3])} failed:\n{result.stdout}\n{result.stderr}")
    return result.stdout


class Client:
    def __init__(self, base):
        self.base = base
        self.headers = {}
        jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))

    def send(self, method, path, body=None, content_type="application/json"):
        headers = dict(self.headers)
        if body is not None:
            if content_type == "application/json":
                body = json.dumps(body).encode()
            headers["Content-Type"] = content_type
        request = urllib.request.Request(self.base + path, data=body, headers=headers, method=method)
        try:
            with self.opener.open(request, timeout=90) as response:
                status, data = response.status, response.read()
        except urllib.error.HTTPError as error:
            status, data = error.code, error.read()
        try:
            return status, json.loads(data) if data else None
        except ValueError:
            return status, data.decode(errors="replace")

    def call(self, method, path, body=None, want=(200, 201, 204), **kwargs):
        status, data = self.send(method, path, body, **kwargs)
        if status not in want:
            raise AssertionError(f"{method} {path}: {status} {data}")
        return data


def wait(what, check, seconds=90):
    deadline = time.time() + seconds
    last = None
    while time.time() < deadline:
        try:
            value = check()
            if value:
                return value
        except Exception as error:  # services are still starting
            last = error
        time.sleep(1)
    raise AssertionError(f"timed out waiting for {what}: {last}")


def step(message):
    print(f"• {message}", flush=True)


def check(condition, message):
    if not condition:
        raise AssertionError(message)


def bencode(value):
    if isinstance(value, int):
        return b"i%de" % value
    if isinstance(value, bytes):
        return b"%d:%s" % (len(value), value)
    return b"d" + b"".join(bencode(k) + bencode(v) for k, v in sorted(value.items())) + b"e"


def alltime_stats():
    """qBittorrent-data.conf with some past traffic.

    Gardarr 1.3.1 cannot register a qBittorrent that never transferred a byte,
    because the global ratio is then "-". Real workers have a history.
    """
    raw = struct.pack(">II", 28, 2)  # QVariantHash with two entries
    for key in ("AlltimeDL", "AlltimeUL"):
        name = key.encode("utf-16-be")
        raw += struct.pack(">I", len(name)) + name + struct.pack(">Iq", 4, 1 << 20)  # qlonglong
    return "[Stats]\nAllStats=@Variant(" + "".join(f"\\x{byte:x}" for byte in raw) + ")\n"


def multipart(fields, file=None):
    boundary = uuid.uuid4().hex
    body = b""
    for name, value in fields.items():
        body += f'--{boundary}\r\nContent-Disposition: form-data; name="{name}"\r\n\r\n{value}\r\n'.encode()
    if file:
        name, data = file
        body += (f'--{boundary}\r\nContent-Disposition: form-data; name="torrent"; filename="{name}"\r\n'
                 "Content-Type: application/x-bittorrent\r\n\r\n").encode() + data + b"\r\n"
    return body + f"--{boundary}--\r\n".encode(), f"multipart/form-data; boundary={boundary}"


def main():
    compose("down", "-v", "--remove-orphans")
    shutil.rmtree(STATE, ignore_errors=True)
    config = STATE / "qbittorrent" / "qBittorrent" / "config"
    config.mkdir(parents=True)
    qbt_password, salt = secrets.token_urlsafe(18), os.urandom(16)
    key = hashlib.pbkdf2_hmac("sha512", qbt_password.encode(), salt, 100000, 64)
    (config / "qBittorrent.conf").write_text(
        "[LegalNotice]\nAccepted=true\n\n[BitTorrent]\nSession\\DefaultSavePath=/downloads\n\n[Preferences]\n"
        "WebUI\\Username=teste\nWebUI\\HostHeaderValidation=false\n"
        f'WebUI\\Password_PBKDF2="@ByteArray({base64.b64encode(salt).decode()}:{base64.b64encode(key).decode()})"\n')

    (config / "qBittorrent-data.conf").write_text(alltime_stats())

    step("starting FreshRSS, qBittorrent, Gardarr and the synthetic feed")
    compose("up", "-d", "feed", "freshrss", "qbittorrent", "gardarr")

    ENV["E2E_FRESHRSS_PASSWORD"] = secrets.token_urlsafe(18)
    # Apache starts only after the entrypoint has prepared the data directory.
    wait("FreshRSS", lambda: compose("exec", "-T", "freshrss", "php", "-r",
                                     "echo @fsockopen('127.0.0.1', 80) ? 'up' : '';") == "up")
    compose("exec", "-T", "-u", "www-data", "freshrss", "sh", "-c",
            "cd /var/www/FreshRSS && ./cli/do-install.php --default-user operador --auth-type form --db-type sqlite "
            "--api-enabled && ./cli/create-user.php --user operador --password \"$1\" --api-password \"$1\" --no-default-feeds",
            "sh", ENV["E2E_FRESHRSS_PASSWORD"])

    step("provisioning Gardarr: administrator, worker and API token")
    admin, password = Client(GARDARR), secrets.token_urlsafe(18) + "aA1!"
    wait("Gardarr", lambda: admin.send("GET", "/v1/setup/")[0] == 200)
    admin.call("POST", "/v1/setup/", {"email": "teste@example.org", "password": password})
    admin.call("POST", "/v1/auth/login", {"email": "teste@example.org", "password": password})
    admin.headers["Origin"] = GARDARR
    worker_body = {"name": "Worker de teste", "url": "http://qbittorrent:8080", "username": "teste", "password": qbt_password}

    def add_worker():
        status, data = admin.send("POST", "/v1/worker/", worker_body)
        if status != 200:
            raise AssertionError(f"{status} {data}")
        return True

    wait("qBittorrent worker", add_worker)
    expires = (datetime.date.today() + datetime.timedelta(days=2)).isoformat()
    # Gardarr seeds its games category; additions must keep that spelling.
    games = [c["name"] for c in admin.call("GET", "/v1/categories") if c["release_type"] == "game"]
    check(games == ["Games"], f"Gardarr's games category: {games}")
    token = admin.call("POST", "/v1/api-tokens", {"name": "scout-e2e", "scope": "write", "expires_on": expires})
    ENV["E2E_GARDARR_TOKEN"] = token.get("token") or token.get("value")
    check(ENV["E2E_GARDARR_TOKEN"], f"no token in {list(token)}")

    step("starting Scout from the image")
    operator = secrets.token_urlsafe(18)
    hashed = subprocess.run(["docker", "run", "--rm", "-i", ENV.get("E2E_SCOUT_IMAGE", "scout:dev"), "hash-password"],
                            input=operator + "\n", capture_output=True, text=True, check=True).stdout.strip()
    ENV["E2E_PASSWORD_HASH"] = hashed
    compose("up", "-d", "scout")
    scout = Client(SCOUT)
    wait("Scout readiness", lambda: scout.send("GET", "/readyz")[0] == 200)
    wait("container healthcheck", lambda: '"healthy"' in compose("ps", "--format", "json", "scout"))

    step("authentication and write protection")
    scout.call("GET", "/api/feeds", want=(401,))
    session = scout.call("POST", "/api/auth/login", {"password": operator})
    scout.call("POST", "/api/profiles", {"name": "x", "kind": "game"}, want=(403,))
    scout.headers["X-CSRF-Token"] = session["csrf"]
    status = scout.call("GET", "/api/status")
    check(status["freshrss"]["available"] and status["gardarr"]["available"], status)

    step("subscribing, categorizing and linking the feed to SpoonGirl")
    profile = next(p for p in scout.call("GET", "/api/profiles") if p["slug"] == "spoongirl")
    check(profile["config"].get("torrent_category") == "Games", profile)
    check(profile["config"].get("torrent_sources") == ["publication"], f"SpoonGirl offers only the publication's links: {profile}")
    feed = scout.call("POST", "/api/feeds", {"url": "http://feed.test/jogos.xml", "category": "Jogos", "profile_id": profile["id"]})["id"]
    scout.call("POST", "/api/feeds", {"url": "http://feed.test/jogos.xml"}, want=(422,))
    # FreshRSS rewrites some characters. The read-after-write check must not take
    # that for a change that was not applied.
    named = {"title": "Jogos & 'demos' \"ção\"", "category": "Ação & 'luta'"}
    scout.call("PATCH", f"/api/feeds/{feed}", named)
    listed = next(f for f in scout.call("GET", "/api/feeds")["feeds"] if f["id"] == feed)
    check((listed["title"].replace("\uff06", "&"), listed["category"]) == (named["title"], named["category"]), listed)
    scout.call("PATCH", f"/api/feeds/{feed}", named)
    scout.call("PATCH", f"/api/feeds/{feed}", {"title": "Jogos de teste", "category": "Jogos"})
    listed = next(f for f in scout.call("GET", "/api/feeds")["feeds"] if f["id"] == feed)
    check((listed["title"], listed["category"], listed["profile_id"]) == ("Jogos de teste", "Jogos", profile["id"]), listed)

    step("subscribing an address that carries a credential")
    credential = secrets.token_hex(16)  # invented; the synthetic server ignores it
    private = f"http://feed.test/outro.xml?passkey={credential}"
    extra = scout.call("POST", "/api/feeds", {"url": private})["id"]
    check(any(f["id"] == extra and f["url"] == private for f in scout.call("GET", "/api/feeds")["feeds"]), "address changed")
    scout.call("POST", "/api/feeds", {"url": private}, want=(422,))

    step("reading thumbnails from FreshRSS before processing and without a profile")

    def unprofiled_items():
        result = scout.call("GET", f"/api/feeds/{extra}/items")
        check(result["feed"]["profile_id"] == 0, "unexpected profile")
        return result["items"] if len(result["items"]) == 2 else None

    cards = {item["title"]: item for item in wait("unprofiled publications", unprofiled_items)}
    check(all(item["parsed"] is None and item["publication_id"] == 0 for item in cards.values()), cards)
    check(cards["Nota ilustrada"]["thumbnail"] == "http://feed.test/imagens/capa.jpg", cards)
    check(cards["Nota sem capa"]["thumbnail"] == "", cards)
    scout.call("DELETE", f"/api/feeds/{extra}", want=(204,))

    def api_requests():
        lines = [line for line in compose("logs", "freshrss").splitlines() if "greader.php" in line]
        return lines if any("subscription/quickadd" in line for line in lines) else None

    # FreshRSS redacts only some parameter names in its access log.
    logged = wait("FreshRSS access log", api_requests)
    check(not any(credential in line for line in logged), "feed address reached a FreshRSS request line")
    check(credential not in compose("logs", "scout"), "feed address in Scout logs")

    step("processing twice: structured pages without duplicates")
    first = wait("publications", lambda: (r := scout.call("POST", f"/api/feeds/{feed}/process"))["read"] == 6 and r)
    again = scout.call("POST", f"/api/feeds/{feed}/process")
    check(again["new"] == 0 and again["updated"] == 0, f"{first} {again}")
    games = scout.call("GET", f"/api/profiles/{profile['id']}/games")
    titles = sorted(g["title"] for g in games)
    check(titles == ["Lanterna de Vidro", "Maré Alta", "Maré Alta", "Órbita Sete"], titles)
    lanterna = scout.call("GET", f"/api/games/{next(g['id'] for g in games if g['title'] == 'Lanterna de Vidro')}")["game"]
    check(len(lanterna["editions"]) == 2 and not lanterna["incomplete"], lanterna)
    check(lanterna["cover"] == "https://images.example.invalid/lanterna/capa.png", lanterna)
    check({e["platform"] for e in lanterna["editions"]} == {"Windows", "Linux"}, lanterna)
    check(any(e["magnets"] for e in lanterna["editions"]), "magnet link lost in FreshRSS")
    raw = json.dumps(scout.call("GET", f"/api/feeds/{feed}/items"))
    check("<script" not in raw and "javascript:" not in raw, "active content reached the API")

    step("home page: one tab per profile, addressed by its slug")
    scout.call("POST", "/api/profiles", {"name": "Clássicos de teste", "kind": "game"})
    profiles = scout.call("GET", "/api/profiles")
    slugs = [p["slug"] for p in profiles]
    check(len(set(slugs)) == len(slugs) and all(re.fullmatch(r"[a-z0-9-]+", s) for s in slugs), slugs)
    for path in ("/", f"/?perfil={profile['slug']}", f"/perfis/{profile['id']}", "/feeds"):
        status, page = scout.send("GET", path)
        check(status == 200 and isinstance(page, str) and '<div id="root">' in page, f"{path}: {status}")

    overview = scout.call("GET", "/api/torrents")
    check(overview["available"] and overview["torrents"] == [], f"feeds must not download: {overview}")
    worker = overview["workers"][0]["id"]
    windows, linux = sorted(lanterna["editions"], key=lambda e: e["platform"], reverse=True)

    def add(edition, fields, file=None):
        body, kind = multipart(fields, file)
        return scout.call("POST", f"/api/editions/{edition}/torrents", body, content_type=kind)

    step("refusing sources the profile does not allow")
    pasted = f"magnet:?xt=urn:btih:{hashlib.sha1(b'scout-e2e-colado').hexdigest()}&dn=Colado.teste"
    info = {b"length": 16384, b"name": b"lanterna-linux-teste", b"piece length": 16384, b"pieces": os.urandom(20)}
    data, file_hash = bencode({b"info": info}), hashlib.sha1(bencode(info)).hexdigest()
    for edition, fields, file in ((windows["id"], {"magnet_uri": pasted}, None),
                                  (linux["id"], {"magnet_uri": windows["magnets"][0]}, None),
                                  (linux["id"], {}, ("teste.torrent", data))):
        body, kind = multipart(dict(fields, request_id=uuid.uuid4().hex, worker_id=worker), file)
        scout.call("POST", f"/api/editions/{edition}/torrents", body, content_type=kind, want=(400,))
    check(scout.call("GET", "/api/torrents")["torrents"] == [], "a refused source reached the worker")

    step("adding the publication's magnet, then repeating the request")
    magnet = windows["magnets"][0]
    info_hash = re.search(r"btih:([0-9a-f]{40})", magnet, re.I).group(1).lower()
    request = {"request_id": uuid.uuid4().hex, "worker_id": worker, "category": "games", "magnet_uri": magnet}
    attempt = add(windows["id"], request)
    check(attempt["status"] == "confirmed", attempt)
    check(add(windows["id"], request)["status"] == "confirmed", "repeat")
    other = add(windows["id"], dict(request, request_id=uuid.uuid4().hex))
    check(other["already_present"], other)

    step("allowing personal .torrent files and adding one to the other edition")
    allowed = dict(profile["config"], torrent_sources=["publication", "file"])
    profile = scout.call("PATCH", f"/api/profiles/{profile['id']}", {"name": profile["name"], "config": allowed})
    check(profile["config"]["torrent_sources"] == ["publication", "file"], profile)
    attempt = add(linux["id"], {"request_id": uuid.uuid4().hex, "worker_id": worker}, ("teste.torrent", data))
    check(attempt["status"] == "confirmed", attempt)
    profile = scout.call("PATCH", f"/api/profiles/{profile['id']}",
                         {"name": profile["name"], "config": dict(profile["config"], torrent_sources=["publication"])})

    def observed():
        value = scout.call("GET", "/api/torrents")
        return value, {link["hash"]: link for link in value["links"]}

    overview, links = observed()
    check(sorted(t["hash"] for t in overview["torrents"]) == sorted([info_hash, file_hash]), overview["torrents"])
    check(len(overview["links"]) == 2 and links[info_hash]["status"] == "observed", overview["links"])
    categories = {t["hash"]: t["category"] for t in overview["torrents"]}
    check(categories[info_hash] == "Games", f"Gardarr's spelling must be kept: {categories}")

    step("linking an existing torrent, pausing and resuming")
    mare = scout.call("GET", f"/api/games/{next(g['id'] for g in games if g['title'] == 'Maré Alta')}")["game"]
    scout.call("POST", f"/api/editions/{mare['editions'][0]['id']}/links", {"worker_id": worker, "hash": file_hash})
    scout.call("POST", f"/api/torrents/{worker}/{info_hash}/pause")
    wait("paused state", lambda: observed()[1][info_hash]["state"].startswith(("STOPPED", "PAUSED")))
    scout.call("POST", f"/api/torrents/{worker}/{info_hash}/resume")
    wait("resumed state", lambda: not observed()[1][info_hash]["state"].startswith(("STOPPED", "PAUSED")))

    step("worker down, then Gardarr down: links survive and nothing is claimed")
    compose("stop", "qbittorrent")
    wait("worker error", lambda: observed()[1][info_hash]["status"] == "worker_unavailable")
    compose("stop", "gardarr")
    overview, links = observed()
    check(not overview["available"] and len(overview["links"]) == 3 and links[info_hash]["status"] == "unknown", overview)
    body, kind = multipart(dict(request, request_id=uuid.uuid4().hex))
    scout.call("POST", f"/api/editions/{windows['id']}/torrents", body, content_type=kind, want=(503,))
    # A stopped qBittorrent can leave its lock behind; the next start then takes
    # itself for a second instance and exits at once.
    (STATE / "qbittorrent" / "qBittorrent" / "config" / "lockfile").unlink(missing_ok=True)
    compose("start", "qbittorrent", "gardarr")

    def recovered():
        overview, links = observed()
        # The reason ends up in the timeout message.
        check(links[info_hash]["status"] == "observed",
              f"{links[info_hash]['status']}, unavailable {overview['unavailable_workers']}, error {overview['error']!r}")
        return True

    wait("recovery", recovered, 120)

    step("FreshRSS down is reported, pages remain")
    compose("stop", "freshrss")
    scout.call("GET", "/api/feeds", want=(503,))
    check(len(scout.call("GET", f"/api/profiles/{profile['id']}/games")) == 4, "pages")
    compose("start", "freshrss")
    wait("FreshRSS back", lambda: scout.send("GET", "/api/feeds")[0] == 200)

    step("restarting Scout keeps pages, links and the session")
    compose("restart", "scout")
    wait("Scout back", lambda: scout.send("GET", "/readyz")[0] == 200)
    check(len(observed()[0]["links"]) == 3, "links lost")

    logs = compose("logs", "scout")
    for name in ("E2E_GARDARR_TOKEN", "E2E_FRESHRSS_PASSWORD", "E2E_PASSWORD_HASH"):
        check(ENV[name] not in logs, f"{name} appears in the logs")

    print("end-to-end test passed")
    if os.environ.get("E2E_KEEP"):
        (STATE / "session.json").write_text(json.dumps({"url": SCOUT, "password": operator}))
        print(f"stack left running; operator password in {STATE / 'session.json'}")


if __name__ == "__main__":
    try:
        main()
    finally:
        if not os.environ.get("E2E_KEEP"):
            compose("down", "-v", "--remove-orphans")
