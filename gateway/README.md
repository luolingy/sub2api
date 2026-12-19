# sub2api-gateway — 不改后端源码的前置功能网关（PoC）

独立的 Go 反向代理，部署在 Sub2API 前面（浏览器/客户端 → gateway → sub2api）。
功能以「模块」形式挂在这个网关的 HTTP 边界上，**Sub2API 后端源码一行都不用改**，
所以升级时直接 `docker pull` 新镜像即可，模块代码和上游保持独立。

## 结论（已验证）

- ✅ 透明转发：路径、查询串、`Authorization`、请求/响应头、`X-Forwarded-*` 全部透传。
- ✅ 请求改写模块：只对显式 `Match` 的 JSON 请求读 body，其它请求（图片/视频/大 body）不缓冲、原样流式通过。
- ✅ SSE 流式：上游 `text/event-stream` 的第一个事件立刻下发，不被网关缓冲。
- ✅ WebSocket 升级（`/v1/realtime`、codex realtime 一类）：`httputil.ReverseProxy` 原生支持，已验证。
- ✅ 网关自有端点（`/_gateway/*`）与上游路由互不干扰。
- ✅ 独立 Go module（`gateway/go.mod`），不影响 `backend/` 的构建、`go test ./...` 和 CI。

## 目录

```
gateway/
├── main.go              启动入口（-config，GATEWAY_CONFIG / GATEWAY_LISTEN / GATEWAY_UPSTREAM 可用）
├── config.go            JSON 配置，严格解析（未知字段会报错）
├── gateway.go           代理 + 模块管线（Guard / Rewriter / Observer / Route / Wrapper / Finisher）
├── modules.go           示例模块：model_alias、response_stamp、info_endpoint、rate_limit、access_log
├── offline_image_tasks.go 后台生图任务、持久化、鉴权隔离和 TTL 清理
├── gateway_test.go      端到端测试（SSE、WebSocket、改写、限流、自有端点、鉴权透传）
├── config.example.json  配置样例
├── Dockerfile           独立镜像（docker build -t sub2api-gateway ./gateway）
└── docker-compose.yml   与 deploy/docker-compose.yml 合并的集成示例
```

## 快速开始

```powershell
cd gateway
Copy-Item config.example.json config.json   # 按需修改 rules
go run . -config config.json
# 期望日志: sub2api-gateway 0.1.0 listening on 127.0.0.1:18082 -> http://127.0.0.1:8081 (modules: ...)
```

验证：

```powershell
curl.exe http://127.0.0.1:18082/health            # 透传到 sub2api
curl.exe http://127.0.0.1:18082/_gateway/info     # 网关自有端点（模块列表、计数）
```

Docker（容器内必须监听 0.0.0.0）：

```powershell
docker build -t sub2api-gateway ./gateway
docker run -d --name sub2api-gateway -p 127.0.0.1:18082:18082 `
  -e GATEWAY_LISTEN=0.0.0.0:18082 `
  -e GATEWAY_UPSTREAM=http://host.docker.internal:8081 `
  -v ${PWD}\gateway\config.json:/etc/sub2api-gateway/config.json:ro `
  sub2api-gateway
```

与仓库现有的 `deploy/docker-compose.yml` 组合（网关和 sub2api 在同一容器内网络，公网只暴露网关）：

```powershell
docker compose -f deploy/docker-compose.yml -f gateway/docker-compose.yml up -d
# 公网入口指向 http://<host>:18082；sub2api 的 8080 不再直接暴露
```

## 内置模块（全是示例，按需删改）

| 模块 | 配置键 | 作用 |
| --- | --- | --- |
| `model_alias` | `model_alias` | 按规则改写顶层 JSON `model` 字段（只匹配 `POST` + `application/json` 的 `/v1/messages`、`/v1/chat/completions`、`/v1/responses`、`/v1/responses/*`）|
| `response_stamp` | `response_stamp` | `ModifyResponse` 给上游响应加 `X-Gateway: sub2api-gateway/0.1.0` 头，不碰响应体 |
| `info_endpoint` | `info_endpoint` | 网关自有端点 `/_gateway/healthz`、`/_gateway/info` |
| `rate_limit` | `rate_limit` | 固定窗口限流，按 `api_key` 或 `ip` 分桶，可只对指定路径生效；超限返回 429 + `Retry-After`，请求不落上游 |
| `access_log` | `access_log` | 记录 method/path/status/duration/ip/key，key 默认打码；`statusCaptureWriter` 不缓冲响应体，SSE/WS 不受影响 |

`model_alias` 的安全细节：请求里出现重复且冲突的顶层 `model` 键时不改写、原样透传，
让 Sub2API 自己的 `RejectConflictingRequestFields` 中间件继续报错；不匹配的模型原样透传。

### 离线生图后台任务

启用 `offline_image_tasks` 后，浏览器可把同样的 `/v1/images/generations` 或 `/v1/images/edits`
请求提交到 `POST /_gateway/image-tasks`。网关先将请求可靠写入任务元数据，再用自己的 worker 继续请求
Sub2API；浏览器断开不会取消上游请求。客户端可轮询 `GET /_gateway/image-tasks` 与
`GET /_gateway/image-tasks/{id}`，图片通过 `GET /_gateway/image-tasks/{id}/images/{index}` 读取。
所有操作必须携带创建任务时相同的 API Key（服务端仅存 SHA-256 所有者标识，不保存明文 key）；
运行中的 key 和请求体只驻留在内存，进程重启会将未完成任务标为失败，不会暗中重复收费。
成功图片与任务元数据保存在独立网关存储卷，默认七天后删除；可以把任务开关关掉回到原有同步请求。

`config.example.json` 默认打开此选项，Docker Compose 使用 `gateway-image-tasks` 持久卷。若自行部署，
确保 `storage_dir` 可由 gateway 非 root 用户写入，并备份/限制该目录；生成图像含用户内容，任何持有原 API
Key 的主体均可读取该用户创建的任务。网关任务属于后端外部扩展，并不会出现在 Sub2API 的后台任务页或 usage 历史里；
图像生成仍由 Sub2API 校验额度并计费。

## 加一个新模块

实现下列接口（按需选一个或多个），再在 `NewGateway` 里注册即可：

```go
type Module interface { Name() string }

// 改写请求体：Match 必须便宜（不读 body），只有匹配的请求才会被缓冲
type RequestRewriter interface {
    Module
    Match(r *http.Request) bool
    Rewrite(body []byte) ([]byte, error)
}

// 观察/修改上游响应头（不要碰 body，以免破坏流式）
type ResponseObserver interface {
    Module
    OnResponse(res *http.Response)
}

// 网关自有路由；Handle 返回 true 表示已写出响应
type RouteProvider interface {
    Module
    Handle(w http.ResponseWriter, r *http.Request) bool
}

// 最早拦截：在读取 body 或连上游之前就能拒绝请求
type RequestGuard interface {
    Module
    Guard(w http.ResponseWriter, r *http.Request) bool
}

// 包装响应写入器：观察最终状态码而不缓冲 body（access_log 用它）
type ResponseWriterWrapper interface {
    Module
    Wrap(w http.ResponseWriter) http.ResponseWriter
}

// 代理请求结束后回调（携带耗时与包装后的 writer）
type FinishObserver interface {
    Module
    OnFinish(w http.ResponseWriter, r *http.Request, d time.Duration)
}
```

配置上给新模块加一个顶层对象（`Config` 字段 + `config.example.json` 条目）。

## 能力边界（不改后端源码的前提下）

**适合放在网关（纯边缘能力）**

- 请求/响应审计、访问日志、Prometheus 指标、trace 注入
- 按 API Key 哈希 / IP / 模型限流，IP 黑名单
- 模型别名、跨实例负载均衡/故障转移（WebSocket 与 `previous_response_id` 需要粘性路由）
- 请求侧内容过滤、缓存（非流式）、协议适配（把外部格式翻译成 `/v1/messages` 等）
- 独立扩展 API（`/_gateway/...`）
- 独立扩展 UI（单独页面/子域名）；往 Sub2API 前端 HTML 注入脚本需同时改写 CSP nonce，脆弱，不建议

**不适合只靠网关（需要改后端或直连数据库）**

- 写回 Sub2API 自己的用量/计费/额度流水：网关能解析 SSE 里的 usage 自行记账，但不能写进 `usage_logs`/账户配额（直连 Postgres 等于耦合 schema，不推荐）
- 账户池调度、并发槽位、失败换号、模型白名单等内部策略
- 管理面板内部页面、菜单、权限
- 任何需要与后端事务保持一致的操作

> 注意：`model_alias` 改写模型后，Sub2API 的模型白名单校验和计费口径都按改写后的模型算，
> 这正是「别名」应有的语义，但配置前要确认分组允许目标模型。

## 与 Sub2API 内置插件系统（`.s2plugin`）的关系

后端自带插件机制（`docs/PLUGIN_DEVELOPMENT.md`）走 gRPC 独立进程 + 受限 iframe UI，但当前宿主只实现了
`openai.oauth.outbound_transport.v1` 一个能力（OpenAI OAuth 账号的出站传输替换），不能当通用功能模块用。
网关方案与它互补：需要替换**出站传输**用内置插件；需要**入口边界**的功能用网关。

## 部署注意

1. **trusted proxies**：让 Sub2API 信任网关来源的转发头，否则它看到的客户端 IP 是网关地址
   （影响限流/会话绑定/审计）：
   `server.trusted_proxies: ["<网关IP或CIDR>"]`，或对应环境变量。
2. 网关到 Sub2API 走内网/本机；直接暴露 8080/8081 会绕过网关模块。
   若公网入口已有 Caddy/Nginx，链路为 客户端 → Caddy → gateway → sub2api。
3. 流式安全：网关自身全量 `FlushInterval: -1`；中间任何一层都不要对 `text/event-stream` 做压缩/缓冲
   （仓库 `deploy/Caddyfile` 已对 `text/*` 排除压缩）。
4. `max_rewrite_body_bytes` 默认 16 MiB：只有被模块 `Match` 的请求会被缓冲，超过即 413；
   图片/视频等大请求走到未匹配的路径不受影响。需要更大时调大并评估内存。
5. `/_gateway/info` 不鉴权，只暴露版本、模块名和计数；公网暴露时在前面加访问限制，或给 `info_endpoint` 关闭。
6. 网关不解析 SSE/WS 内容（纯透传）；如果模块要读流式 body，需要自己做增量解析并注意内存上限。

## 测试

```powershell
cd gateway
$env:GOTOOLCHAIN='local'; $env:GOPROXY='off'
go test ./... -count=1
```

覆盖：路径/查询串/鉴权/`X-Forwarded-For` 透传、model 改写、冲突重复键原样透传、
超限 413、SSE 首事件不被缓冲、自有端点不落上游、WebSocket 升级。
另外覆盖：限流 429（含 `Retry-After`）、按 API Key 分桶、路径过滤、访问日志状态码捕获。
