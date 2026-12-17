# End-to-end test

`run.py` starts disposable containers — FreshRSS 1.30.4, qBittorrent 5.2.3, Gardarr
1.3.1, a synthetic feed and the Scout image — and drives the whole flow through
the Scout API. qBittorrent has no route to the internet, every credential is
generated for the run, and the feed only contains invented data.

```sh
docker build -t scout:dev .
python3 e2e/run.py
```

`E2E_KEEP=1` leaves the stack running for manual inspection at
`http://127.0.0.1:18080`; remove it with
`E2E_ENCRYPTION_KEY=x docker compose -f e2e/compose.yaml down -v`.

The Gardarr 1.3.1 image is published for amd64 only and does not run under QEMU
emulation. On an arm64 machine, build that tag from a Gardarr checkout with a
Dockerfile that compiles `backend/` natively (CGO is needed), then run:

```sh
E2E_GARDARR_IMAGE=my/gardarr:1.3.1 E2E_GARDARR_PLATFORM=linux/arm64 python3 e2e/run.py
```
