# Deploying to Production

Run Blip behind a TLS-terminating reverse proxy, supervised by systemd or Docker.

Docker specifics live in [Running with Docker](running-with-docker.md); this guide covers the proxy,
TLS, process supervision, and host tuning that apply either way.

## Target shape

```
Internet ──TLS──► Nginx or Caddy ──HTTP──► Blip (127.0.0.1:8080)
```

The proxy terminates TLS, and Blip binds to loopback only. Blip itself speaks no TLS and has no
authentication, so it must never be the public listener.

## Restricted deployment

Use [deploy/compose.yaml](../../deploy/compose.yaml) as a separate stack for **one trusted
audience**. Its [Nginx configuration](../../deploy/nginx.conf) requires a client certificate
issued by a dedicated CA. Anyone with such a certificate and an allowed Origin can read every
message. The backend has no host port. Only the proxy listens on host loopback, by default at
8443. Keep that binding for local validation. Expose a private interface only after network
policy and TLS tests pass.

Run this example from the repository root with Docker Compose. Supply a verified image, an
exact browser origin and a directory containing only `server.crt`, `server.key` and
`client-ca.crt`. Protect the key, keep the CA signing key offline and use different server and
client credentials. The example values below are placeholders.

```sh
export BLIP_IMAGE=blip:verified
export BLIP_ORIGIN=https://app.example.com
export BLIP_TLS_DIR=/etc/blip/tls
docker compose -f deploy/compose.yaml up -d --wait
```

The example caps upgraded requests at three per certificate and 100 overall. These are sample
limits. Record expected peak clients, publishing rates, payload sizes, latency budget, allowed
loss and recovery time. Exercise a peak burst, slow readers and reconnects. Measure memory,
file descriptors, CPU, egress, evictions and end-to-end delay. Reduce admission limits until
the workload fits the measured budget. Multiple relay replicas partition the audience.

Certificate validation happens on connection. Existing sockets can outlive certificate expiry.
Before use, assign an owner for rotation, revocation and active disconnects. On suspected
disclosure restrict ingress, revoke or replace trust, terminate active sessions, preserve minimal
incident evidence and assess notification duties. Test reconnects with fresh credentials.
Review proxy and service log access, retention, deletion, incident ownership and applicable
privacy requirements with the operator. Keep payload logging off.

Run `bash scripts/check-deployment.sh blip:dev` after building the local image. It creates
separate temporary server and client CAs, uses a random loopback port and tears down its own
Compose project. It sets an unreachable HTTP proxy on the test backend to exercise the direct
health probe. The checks cover missing certificates, a client certificate issued by the server
CA, disallowed Origin and public routes. After one certificate reaches its three-connection
limit, a second certificate on the same host connects and relays a message to the first.
Production CA policy, network reachability and workload capacity require separate tests.

The standalone Nginx and Caddy examples below expose only `/` and `/ws` over HTTPS.
Neither authenticates clients. Add admission controls for the intended audience before
using either with restricted data.

## Checklist

- [ ] Build a stripped binary (`make release`) or image (`docker build`)
- [ ] Bind a host process to `127.0.0.1:8080` or keep the container backend on a private network without a published port
- [ ] Set and test connection limits per client and across the relay
- [ ] `ALLOWED_ORIGINS` set to your real front-end origins — never `*`
- [ ] Reverse proxy configured with WebSocket upgrade headers and long read timeouts
- [ ] TLS certificate installed and auto-renewing
- [ ] Process supervised with restart-on-failure
- [ ] `/test` blocked at the proxy
- [ ] Firewall blocks direct access to 8080
- [ ] Logs shipped somewhere durable

## Configure the server

```bash
SERVER_PORT=127.0.0.1:8080
ALLOWED_ORIGINS=https://chat.example.com,https://www.example.com
MAX_MESSAGE_SIZE=1024
RATE_LIMIT_BURST=10
RATE_LIMIT_REFILL_INTERVAL=1
```

Origins are matched exactly on `scheme://host`, and the port is part of the host — `https://example.com`
does not cover `https://www.example.com`. See the
[configuration reference](../reference/configuration.md#origin-matching).

## Nginx

Include the following file in the Nginx `http` context. On hosts using
`/etc/nginx/sites-available/blip`, install the certificate and key at the configured paths
before enabling the site. Replace the example hostname and certificate paths throughout.

The [connection limits](https://nginx.org/en/docs/http/ngx_http_limit_conn_module.html)
below allow ten concurrent `/ws` requests per source IP and 100 total for this virtual
server. Excess requests receive HTTP 429. These sample limits apply after the request
headers have been read. They do not bound incomplete handshakes or traffic to `/`.
Use them when Nginx sees the client address directly. Users behind a shared NAT can
consume the same allowance. Behind another proxy, verify trusted address forwarding
or use the [certificate-based example](#restricted-deployment).

```nginx
limit_conn_zone $binary_remote_addr zone=blip_ip:1m;
limit_conn_zone $server_name zone=blip_server:1m;

upstream blip_backend {
    server 127.0.0.1:8080;
}

server {
    listen 443 ssl;
    http2 on;
    server_name chat.example.com;

    ssl_certificate     /etc/letsencrypt/live/chat.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/chat.example.com/privkey.pem;
    ssl_protocols       TLSv1.2 TLSv1.3;
    ssl_session_cache   shared:SSL:10m;

    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
    add_header X-Frame-Options "DENY" always;
    add_header X-Content-Type-Options "nosniff" always;
    add_header Referrer-Policy "strict-origin-when-cross-origin" always;

    location = /ws {
        limit_conn blip_ip 10;
        limit_conn blip_server 100;
        limit_conn_status 429;
        proxy_pass http://blip_backend/ws;
        proxy_http_version 1.1;

        # Required for the upgrade to succeed
        proxy_set_header Upgrade    $http_upgrade;
        proxy_set_header Connection "upgrade";

        proxy_set_header Host              $host;
        proxy_set_header Origin            $http_origin;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # Allow idle connections to receive Blip's 54-second pings.
        proxy_read_timeout 86400;
        proxy_send_timeout 86400;
        proxy_buffering    off;
    }

    location = / {
        proxy_pass http://blip_backend/;
        proxy_set_header Host            $host;
        proxy_set_header X-Real-IP       $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }

    location / { return 404; }

    access_log /var/log/nginx/blip-access.log;
    error_log  /var/log/nginx/blip-error.log;
}

server {
    listen 80;
    server_name chat.example.com;
    return 301 https://$server_name$request_uri;
}
```

```bash
sudo ln -s /etc/nginx/sites-available/blip /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl reload nginx
```

The `Origin` header must survive the hop — Blip rejects handshakes without it. Nginx forwards it
by default; the explicit `proxy_set_header Origin $http_origin` guards against a global config that
strips it.

## Caddy

Caddy handles WebSocket upgrades automatically. The [route blocks](https://caddyserver.com/docs/caddyfile/directives/handle)
limit forwarding to the two public paths. Enforce per-client and aggregate connection
limits upstream of this example.

```caddy
chat.example.com {
	header {
		Strict-Transport-Security "max-age=31536000; includeSubDomains"
		X-Frame-Options "DENY"
		X-Content-Type-Options "nosniff"
		Referrer-Policy "strict-origin-when-cross-origin"
	}

	@relay path / /ws
	handle @relay {
		reverse_proxy 127.0.0.1:8080
	}
	handle {
		respond 404
	}

	log {
		output file /var/log/caddy/blip.log
		format json
	}
}
```

## TLS with Let's Encrypt

Start with a working HTTP site for the domain. Use [Certbot's Nginx plugin](https://eff-certbot.readthedocs.io/en/stable/using.html#nginx)
to obtain the certificate before loading the HTTPS configuration above. Check that
the generated paths match the site.

```bash
sudo apt install certbot python3-certbot-nginx
sudo certbot certonly --nginx -d chat.example.com
sudo certbot renew --dry-run
```

Verify that automatic renewal is scheduled and that Nginx reloads the renewed certificate.
Caddy handles renewal internally.

Once TLS is live, clients dial `wss://chat.example.com/ws`. Browsers refuse plain `ws://` from an
HTTPS page.

## systemd

Use the [system service](../../deploy/blip.service) for a Linux host with a local reverse
proxy. The service runs as `blip` and sends logs to the journal. Keep the executable, parent
directories and configuration under root ownership. Blip needs no write access to them.
[ProtectSystem=strict](https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html#ProtectSystem=)
also makes the installation read-only inside the service.

These are first-install commands for a verified Linux amd64 binary. On ARM64 use
`bin/linux/blip-arm64`. Replace the example origin before starting the service.
If the dedicated account and group already exist, skip `useradd`.

```bash
sudo useradd --system --user-group --no-create-home --shell /bin/false blip
sudo install -d -o root -g root -m 0755 /opt/blip /opt/blip/bin
sudo install -o root -g root -m 0755 bin/linux/blip-amd64 /opt/blip/bin/blip
sudo install -d -o root -g root -m 0750 /etc/blip
printf '%s\n' 'ALLOWED_ORIGINS=https://chat.example.com' | sudo install -o root -g root -m 0600 /dev/stdin /etc/blip/blip.env
sudo install -o root -g root -m 0644 deploy/blip.service /etc/systemd/system/blip.service
sudo systemd-analyze verify /etc/systemd/system/blip.service
sudo systemctl daemon-reload
sudo systemctl enable --now blip
sudo systemctl status blip
sudo journalctl -u blip -f
```

For an existing installation, stop the service before replacement. If `blip` owned the old
installation, move it aside and install a verified binary into fresh root-owned directories.
Preserve the reviewed origin list in `/etc/blip/blip.env`. The unit requires that file.
Leave `SERVER_PORT` out of it to keep the unit's loopback binding. Check permissions with
`stat -c '%U %G %a %n' /opt/blip /opt/blip/bin /opt/blip/bin/blip` and expect `root root 755`
on all three paths. Reload systemd and start the service after updating the unit.

systemd sends `SIGTERM` on stop, which triggers the graceful shutdown path: stop accepting
connections, close the HTTP server (15s budget), then close every WebSocket connection (15s budget),
with a cooperative 30s budget overall. `TimeoutStopSec` must exceed that, or systemd will `SIGKILL` mid-drain.

## Firewall

```bash
sudo ufw allow 22/tcp
sudo ufw allow 80/tcp
sudo ufw allow 443/tcp
sudo ufw deny 8080/tcp
sudo ufw enable
```

Binding to `127.0.0.1:8080` already prevents external access; the deny rule is defense in depth.

## Health checks and monitoring

`GET /` returns `200` with `Blip server is running!` and is what the Docker and Compose health
checks poll:

```bash
curl -fsS https://chat.example.com/ || echo "unhealthy"
```

It confirms only that the HTTP listener answers — it reports nothing about hub state or connection
count. The server exposes **no metrics endpoint**, so operational visibility comes from the logs. They are
`log/slog` key-value records written to **stderr**, at the level set by `LOG_LEVEL` (default `info`):

```
time=2026-07-23T15:51:57.081+02:00 level=INFO msg="client registered" addr=[::1]:65503 total_clients=1
```

Messages to alert on:

| `msg`                                            | Level | Meaning                                      |
| ------------------------------------------------ | ----- | -------------------------------------------- |
| `blocked WebSocket connection from disallowed origin` | WARN | Misconfigured `ALLOWED_ORIGINS` or an attack |
| `rate limit exceeded; discarding message`        | WARN  | A client is flooding (once per episode)       |
| `dropping client with a full send buffer`        | WARN  | A slow consumer was dropped                   |
| `hub shutdown timed out...`                      | ERROR | Shutdown did not drain within its budget      |

`rate limit exceeded; discarding message` is logged when a client's first message is discarded after
one was last allowed, so it marks the start of throttling, not each dropped message: a client that
keeps flooding produces at most one line per message the limiter lets through, not one per frame.
Do not count these lines as a measure of dropped messages.

`client registered` and `client unregistered` carry `total_clients`, which is the closest thing to a
connection-count gauge. Do not run production at `LOG_LEVEL=debug`: it logs every inbound message and
every broadcast, which is both a throughput cost and a privacy exposure, since message bodies end up
in the log.

## Scaling

Each connection costs two goroutines (a read pump and a write pump) plus a 256-message send buffer.
Vertical scaling is the simple path — raise `LimitNOFILE` and the kernel limits below.

```
# /etc/security/limits.conf
blip soft nofile 65536
blip hard nofile 65536
```

```
# /etc/sysctl.conf
net.core.somaxconn = 4096
net.ipv4.tcp_max_syn_backlog = 4096
net.core.rmem_max = 16777216
net.core.wmem_max = 16777216
```

Apply with `sudo sysctl -p`.

**Horizontal scaling does not work as-is.** The hub is in-process, so a client on instance A never
receives messages from a client on instance B. Running several instances behind a load balancer
partitions the chat room. Multi-instance operation would require a shared bus (Redis pub/sub, NATS)
that the codebase does not have.

## Rollback

The deployable artifact is a single static binary with no migrations or persistent state, so
rollback is: stop the service, swap the binary, start it. Keep the previous binary next to the
current one, and version-control only non-secret configuration.

## Related

- [Running with Docker](running-with-docker.md) — container deployment
- [Security hardening](security-hardening.md) — origin, rate limit, and TLS rationale
- [Configuration reference](../reference/configuration.md) — every environment variable
- [Building and releasing](building-and-releasing.md) — producing the binary
