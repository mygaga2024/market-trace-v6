# Market Trace V6 · Go Edition

A/B 股实时行情、量化分析、用户权限、交易执行与托管交易的 Go Web 控制台。界面采用深松绿色侧栏与浅灰工作面，按新版授权中心面板重新设计。

**版本**: 2.6.1 · **Go**: 1.23+ · **端口**: 19377 · **部署**: 单二进制 / Docker

## 快速启动

```bash
go run ./cmd/mt6
```

打开 `http://localhost:19377`，首次访问会进入注册页。第一个账户自动成为管理员。

常用环境变量：

| 变量 | 默认值 | 说明 |
|------|--------|------|
| `PORT` | `19377` | HTTP 监听端口 |
| `MT6_ADDRESS` | `0.0.0.0:19377` | 完整监听地址，设置后覆盖 `PORT` |
| `MT6_DATA_DIR` | `data/go` | 持久化目录 |
| `SESSION_TTL` | `168h` | 登录会话有效期 |
| `ALLOW_REGISTRATION` | `true` | 是否允许后续公开注册 |
| `API_TOKEN` | 空 | 可选的自动化 Bearer Token；占位符 `your-*` 视为未配置 |
| `MT6_HTTPS` | `false` | 登录 Cookie 是否使用 Secure |
| `MT6_MARKET_STALE_AFTER` | `3m` | 连续竞价期间快照允许的最大延迟 |
| `TUSHARE_TOKEN` | 空 | Tushare 日线 Token；只通过环境变量或本地凭据注入 |
| `TRADING_MODE` | `paper` | `paper` 模拟盘，`live` 官方券商网关 |
| `ALLOW_LIVE_TRADING` | `false` | 实盘总开关，必须显式开启 |
| `ALLOW_LIVE_CUSTODY` | `false` | 实盘托管二次开关 |

## 账户与登录

- 本地账户密码使用 Argon2id 加盐哈希，正文与日志中不保存明文。
- 登录成功后使用 `HttpOnly`、`SameSite=Strict` 会话 Cookie。
- 管理员可在“用户管理”中开关其他账户的交易权限。
- 自助注册、微信首次登录和应用内扫码创建的非管理员账户默认**不带交易权限**；管理员确认后才能交易。
- 系统设置页支持修改密码。
- 微信扫码登录：支持微信开放平台网站应用 OAuth（`snsapi_login`），配置 AppID、AppSecret 和回调域名后启用。
- 应用内扫码登录：桌面生成一次性二维码，手机在已登录 Market Trace 后扫码确认，桌面获得同一账户的新会话。
- 扫码授权二维码 3 分钟有效、只能使用一次；桌面只拿到随机轮询凭证，不需要传输密码。

微信扫码登录环境变量：

```dotenv
WECHAT_APP_ID=
WECHAT_APP_SECRET=
WECHAT_REDIRECT_URL=https://your-domain.example/auth/wechat/callback
```

微信开放平台要求网站应用通过主体审核、配置授权回调域名，回调地址必须与平台后台登记值一致。未配置时微信按钮保持禁用，应用内设备扫码仍可备用。

## 交易与托管

应用内置一个默认 100 万元资金的模拟券商账户，可在“交易终端”进行买入、卖出、限价委托、撤单和持仓估值。模拟成交会计算佣金和卖出印花税。

实盘能力通过登录后的官方券商网关执行：

```text
Market Trace (NAS)
        │ HTTPS + HMAC-SHA256
        ▼
Official Broker Gateway
        │ 券商官方 SDK / 授权通道
        ▼
Broker / Account
```

启用实盘需要同时满足：

1. `TRADING_MODE=live`
2. `ALLOW_LIVE_TRADING=true`
3. 配置 `BROKER_GATEWAY_URL`、`BROKER_GATEWAY_KEY_ID`、`BROKER_GATEWAY_SECRET`、`BROKER_ACCOUNT_ID`
4. 托管交易还需 `ALLOW_LIVE_CUSTODY=true`，并在界面输入 `ENABLE CUSTODY` 二次确认

网关签名协议和接口约定见 [BROKER_GATEWAY.md](BROKER_GATEWAY.md)。没有官方网关、券商授权和账户凭据时，服务会安全降级为模拟盘，绝不伪造实盘成交。

托管引擎仅使用评分、置信度、单次金额上限和可用持仓做确定性判断；限制在 A 股连续竞价时段，同一股票同方向每日最多执行一次。启用实盘托管前必须自行完成券商风控、合规和资金上限评估。

## 行情与分析

- 东方财富实时指数与自选股报价。
- Tushare 日 K 主源，按 `pct_chg` 重建连续价格并在页面标注“收益连续”。
- Tushare 失败时自动降级东方财富、腾讯前复权 K 线。
- MA、RSI、MACD、KDJ、ATR、布林带、量比、支撑阻力。
- 可解释评分、动作、置信度与风险等级。
- 数据不可用时显式降级，不使用模拟价格参与评分。
- 行情快照统一记录来源、数据时间、接收时间、延迟、陈旧状态与完整度；陈旧数据不参与风控宽度或买卖方向。

## 30 分钟个股监控

```bash
go run ./cmd/mt6-monitor -symbol 600590
go run ./cmd/mt6-monitor -symbol 600590 -json
```

监控命令会联合：

- Tushare 日线与东方财富实时报价。
- 东方财富个股资讯和公告，默认回看 72 小时。
- 技术评分、市场风险、动态支撑压力和数据质量。

输出固定为 `BUY`、`SELL` 或 `HOLD`。重大负面事件可以否决买入；普通新闻不会单独触发买入。资讯源失败或行情陈旧时输出 `HOLD`，不会猜测方向。`-market-hours-only` 默认开启，只在中国 A 股交易时段运行。

NAS 服务可内置每 30 分钟监控循环，并通过 `notify` 推送企业微信：

```dotenv
MT6_MONITOR_ENABLED=true
MT6_MONITOR_SYMBOL=600590
MT6_MONITOR_INTERVAL=30m
MT6_NOTIFY_URL=http://127.0.0.1:37879
MT6_NOTIFY_APP_ID=7
MT6_NOTIFY_TOKEN=<notify 应用 Token>
```

## 架构

```text
cmd/mt6                 Go 服务入口
internal/auth           Argon2id、会话、限流、一次性设备扫码
internal/config         环境配置
internal/market         行情、K 线降级、指标计算与决策
internal/store          用户、自选、决策、审计、交易 JSON 持久化
internal/trading        模拟券商、官方网关客户端、托管引擎
internal/server         net/http 路由、鉴权和 API
web                     内嵌 HTML/CSS/JS 前端资源
```

状态文件使用临时文件 + `fsync` + 原子替换写入，权限为 `0600`。

## 主要 API

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/health` | 服务与行情健康状态 |
| `POST` | `/api/v1/auth/register` | 注册本地账户 |
| `POST` | `/api/v1/auth/login` | 登录 |
| `POST` | `/api/v1/auth/logout` | 退出登录 |
| `POST` | `/api/v1/auth/password` | 修改密码 |
| `GET` | `/api/v1/auth/status` | 登录/注册/扫码状态 |
| `GET` | `/api/v1/auth/qr/start` | 生成应用内扫码请求与二维码 |
| `GET` | `/api/v1/auth/qr/status` | 桌面轮询扫码授权状态 |
| `POST` | `/api/v1/auth/qr/approve` | 手机确认授权桌面临时登录 |
| `GET` | `/api/v1/auth/wechat/start` | 发起微信开放平台扫码授权 |
| `GET` | `/auth/wechat/callback` | 微信授权回调并创建/登录本地账户 |
| `GET` | `/api/v1/dashboard` | 控制台聚合数据（含 `market_breadth` 全市场涨跌家数） |
| `GET/POST` | `/api/v1/trading/orders` | 查询/提交委托 |
| `POST` | `/api/v1/trading/orders/{id}/cancel` | 撤单 |
| `GET` | `/api/v1/trading/account` | 账户与持仓 |
| `GET/PUT` | `/api/v1/custody` | 托管参数 |
| `POST` | `/api/v1/custody/run` | 手动执行一次托管检查 |
| `GET` | `/api/v1/users` | 用户列表（管理员） |
| `POST` | `/api/v1/users/{id}/trading` | 设置交易权限（管理员） |

完整行情、自选、审计和风控端点参见 `internal/server/server.go`。

扫码授权后的桌面临时会话继承授权账户的权限。若该账户已开启交易权限，桌面端可以提交委托；实盘仍受 `TRADING_MODE`、官方券商网关和托管双重开关约束。

## 测试与 Docker

```bash
go test ./...
go test -race ./...
go vet ./...
python3 -m pytest tests/ -v
```

```bash
docker compose up -d --build app
curl -s localhost:19377/health
```

Docker 使用多阶段构建，最终运行层只包含静态 Go 二进制、CA 证书和时区数据。Web 资源通过 `go:embed` 打入二进制。

## Python 版本

原有 FastAPI + Agent 实现继续保留，用于回滚和结果对照：

```bash
python3 main.py
docker build -f Dockerfile.python -t market-trace-v6-python .
```
