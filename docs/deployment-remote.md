# 远程部署拓扑

> 本文档覆盖把服务暴露到本机之外的四种部署拓扑与反向代理要求。阅读时机：配置远程访问或对外暴露前。安全模型见 [security.md](security.md)；启动参数见 [deployment.md](deployment.md)；自启动与系统服务见 [deployment-runtime.md](deployment-runtime.md)。

服务本身不终止 TLS。浏览器与 MCP 客户端都携带 Bearer 令牌，远程链路必须由外部设施保护。

## 拓扑 A：仅本机（默认）

服务监听 `127.0.0.1`，管理台与 MCP 只在本机访问。适合单机运维和个人使用；无需 `--allow-remote`。

## 拓扑 B：SSH 隧道

服务仍监听回环地址，通过 SSH 本地转发访问：

```bash
ssh -N -L 8080:127.0.0.1:8080 user@server
```

随后在本机打开 `http://127.0.0.1:8080`。不需要开放额外端口，也不需要 `--allow-remote`。

## 拓扑 C：HTTPS 反向代理

由同机的 Nginx/Caddy 等代理终止 TLS，上游指向 `127.0.0.1:8080`；服务保持回环监听，不需要 `--allow-remote`。

代理必须：

- 保留原始 `Host`（例如 Nginx `proxy_set_header Host $http_host;`，保留非默认端口）。服务用 `Host` 与浏览器 `Origin` 做同源比较；把 `Host` 改成 `127.0.0.1:8080` 会导致 `403 origin_forbidden`。
- 转发 `Authorization` 与 `Last-Event-ID` 请求头（代理默认透传，不要剥离）。
- 不缓存 API 响应。
- 对 `GET /api/events`（SSE 长连接）关闭响应缓冲与压缩，并设置足够长的读超时：事件帧必须在下发时立即到达浏览器，缓冲或压缩会攒批延迟甚至长时间不下发。服务端响应已带 `X-Accel-Buffering: no`，仍建议为 `/api/events` 单独配置 `proxy_buffering off` 与 `gzip off`；读超时应明显大于 15 秒心跳间隔（例如 1 小时或更长）。
- Caddy 等默认逐帧流式转发的代理可直接使用；请避免为 `/api/events` 启用会缓冲的编码/压缩，并确认空闲超时不会在 15 秒心跳前断开连接。

Nginx 片段：

```nginx
location = /api/events {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_http_version 1.1;
    proxy_set_header Connection "";
    proxy_buffering off;
    proxy_cache off;
    gzip off;
    proxy_read_timeout 3600s;
}

location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_read_timeout 120s;
}
```

服务同时接受 `http`/`https` 的 Origin scheme，因此 HTTPS 代理转到 HTTP 上游不需要额外开关。若代理与服务不在同一台机器，可让服务监听内网地址并加 `--allow-remote`，再用防火墙只允许代理访问。

## 拓扑 D：直接监听非回环地址（不推荐）

```bash
./agent-ssh-proxy --listen 0.0.0.0:8080 --allow-remote
```

此时令牌、命令与输出均以明文经过网络；只应在完全隔离、可信的网络中使用。即使有同源检查，也不能替代 TLS 与网络隔离。
