# Self-hosted relay / 自建中继

Visor provides no public relay. Use a nearby public Linux host with DNS pointing at it, a trusted TLS certificate and sufficient upstream bandwidth. Start with 1 vCPU and 1 GB for light use. Choose **one** backend below, then configure TLS.

Visor 不提供公共中继。准备一台就近的公网 Linux 主机，将域名解析到主机，申请可信证书。轻量使用可从 1 核 1 GB 起步。下列两种后端部署方式任选一种，再配置反向代理。

| Scope / 范围 | Ports / 端口 | Purpose / 用途 |
| --- | --- | --- |
| Public Linux host / 公网服务器 | TCP 443 | HTTPS and WebSocket upgrades (WSS), including video, pairing and transfers / 远控、配对、文件共用 |
| Optional / 可选 | TCP 80 | HTTP certificate challenge or HTTPS redirect only / 仅按证书验证或跳转需要开放 |
| Loopback / 仅本机 | TCP 8090 | Go relay behind the reverse proxy / 后端监听，禁止公网直开 |
| Trusted LAN to desktop / 可信局域网访问电脑 | UDP 18923, UDP 18912, TCP 18914 | Discovery and pairing, direct stream/input, LAN files respectively / 发现配对、直连画面与输入、文件。后两项冲突时会自动选空闲端口，优先按程序放行 |

No inbound UDP is required on the VPS. Both clients connect outbound on TCP 443. Do not forward the LAN ports to the internet. 公网中继无需入站 UDP，两端主动访问 TCP 443，不要映射电脑的局域网端口。

## A. Docker Compose

Run from the repo root with Docker and Compose v2. 在仓库根目录执行，首次构建需能拉取镜像与 Go 模块。

```sh
cd deploy
umask 077
test -f .env || cp .env.example .env
docker compose up -d --build --wait
docker compose ps
curl -fsS http://127.0.0.1:8090/api/v1/health
```

`VISOR_BIND=127.0.0.1` and `VISOR_PORT=8090` configure the host mapping. An empty `VISOR_API_KEY` generates a private admin key in `/data/.admin` on first start. To supply your own, set it privately in `.env` and recreate the service. The named volume `state` holds the key, SQLite database and artifacts. Back it up before upgrades. Avoid `down -v`.

`VISOR_BIND` 和 `VISOR_PORT` 控制宿主机映射，默认仅回环地址。留空 `VISOR_API_KEY` 会在首次启动时生成管理员密钥，保存在容器的 `/data/.admin`。也可在私有的 `.env` 指定强随机值后重建服务。升级前备份名为 `state` 的卷，里面有密钥、数据库和附件，请勿删除卷。

## B. Linux amd64 binary / 单二进制

Download `visor-relay-linux-amd64` from [Releases](https://github.com/imchao9/visor/releases). Use a dedicated unprivileged Linux user. Run the following from the directory containing the binary. Keep the same working directory on restart. Use a service manager for unattended operation.

下载上述文件，以专用非 root 用户进入文件所在目录，执行以下命令。使用 OpenSSL 在本地生成并保留密钥，重启时保持工作目录一致。长期运行可交给服务管理器托管。

```sh
set -eu
umask 077
chmod 700 ./visor-relay-linux-amd64
mkdir -p state/artifacts
test -s state/.admin || openssl rand -hex 32 > state/.admin
export VISOR_API_KEY="$(cat state/.admin)"
test -n "$VISOR_API_KEY"
exec ./visor-relay-linux-amd64 -addr 127.0.0.1:8090 \
  -db ./state/visor.db -artifacts ./state/artifacts
```

The binary has no automatic key generation. Without `VISOR_API_KEY` or `-api-key`, global authentication is disabled. Prefer the environment to command-line secrets. Never give the admin key to a phone. Protected endpoints use the Authorization Bearer header. The host registers for a node credential and creates a five-minute code for device-scoped pairing. Registration, health checks and release downloads are public. Apply rate limits and avoid logging query strings or credentials.

单二进制不会自动生成密钥。未设置环境变量或 `-api-key` 将关闭全局鉴权，请优先用环境变量。受保护接口通过 Authorization Bearer 鉴权，手机扫码获取设备级权限，无需管理员密钥。主机注册后可申请 5 分钟有效的配对码。注册、健康检查和版本下载为公开路由，建议限制频率，避免记录查询参数和凭据。

## HTTPS / WSS (Nginx)

Replace the example domain and certificate paths. Place this block in the Nginx `http` context. Forward all paths unchanged. The upload limit allows the 200 MiB file limit plus request overhead.

将以下配置放到 Nginx 的 `http` 块内，替换示例域名和证书路径。保留全部请求路径和升级头，上传限制为单文件 200 MiB 另加请求开销。

```nginx
map $http_upgrade $visor_connection {
    default upgrade;
    '' close;
}
server {
    listen 443 ssl;
    server_name relay.example.org;
    ssl_certificate /etc/letsencrypt/live/relay.example.org/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/relay.example.org/privkey.pem;
    client_max_body_size 210m;
    access_log off;
    location / {
        proxy_pass http://127.0.0.1:8090;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $visor_connection;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
        proxy_buffering off;
        proxy_request_buffering off;
    }
}
```

## Verify / 验收

```sh
sudo nginx -t && sudo systemctl reload nginx
curl -fsS http://127.0.0.1:8090/api/v1/health
curl -fsS https://relay.example.org/api/v1/health
```

Both responses should contain `"status":"ok"` and `"service":"visor-server"`. In the desktop relay settings enter the HTTPS origin only, save and generate a QR. Scan on Android, turn off Wi-Fi and verify a live stream, Skydive typing, a file in each direction and a clipboard item with sync enabled. If health succeeds but video fails, check WebSocket upgrades and proxy timeouts. To return to LAN, clear the relay on both ends and pair again.

两次响应都应显示服务为 `visor-server`、状态为 `ok`。在电脑中继设置中只填 HTTPS 根地址，保存后生成二维码。手机扫码后关闭 Wi-Fi，分别验证画面、Skydive 输入、双向文件及开启同步后的剪贴板。健康检查成功但无画面时，检查 WebSocket 升级头和超时。恢复直连时清空两端地址并重新配对。
