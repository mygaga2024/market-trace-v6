# PROJECT_STATUS — Market Trace V6

## 版本

**2.6.1**

## 当前开发计划

- 2026-12-08：Phase 0「契约与可观测性」已完成并部署，统一记录
  `source`、`as_of`、`received_at`、`delay_ms`、`stale` 和完整度。
- 陈旧报价与不足 60 日的 K 线样本不再产生买卖方向；陈旧行情不参与市场宽度和 RAI。
- Tushare Token 已安全配置；日线主源已接入，实时报价仍使用东方财富。
- 当前 Token 实测可访问 `daily`、`adj_factor`、`stock_basic`、`index_daily`；暂无权访问
  `moneyflow`、`rt_k`、`rt_min` 和 `anns_d`。
- 已新增 600590 的 30 分钟监控命令，联合技术面、东方财富资讯与公告生成明确
  `BUY / SELL / HOLD` 信号；交易时段外和休市日自动跳过。
- NAS 服务已支持内置 30 分钟监控循环，并通过 `notify → 企业微信行情监控助手`
  推送到手机；Codex 对话不再是必需通道。
- 2026-12-18：Go 控制台「控制总览 → 主要指数」新增沪深京全市场上涨、下跌、平盘家数；
  东方财富按上证、深证、北交所三交易所汇总，接口返回 `market_breadth` 并附带数据时间和陈旧标记。
- 下一阶段为 Phase 1「单股盘中结构」，暂不启用实盘托管和自动交易。

## 已知问题

<!-- 暂无已知严重 bug -->
<!-- 发现新问题时在此追加，格式: YYYY-MM-DD | 问题描述 | 临时方案 -->
| 日期 | 问题 | 临时方案 |
|------|------|----------|
| 2026-10-20 | 微信扫码登录尚未配置开放平台 AppID/AppSecret/回调域名 | 入口保持禁用；配置 `WECHAT_APP_ID`、`WECHAT_APP_SECRET`、`WECHAT_REDIRECT_URL` 后启用 |
| 2026-10-20 | 应用内扫码登录要求手机端先登录同一 NAS 服务 | 二维码 3 分钟有效、单次使用；未登录时先完成手机账号登录 |
| 2026-10-20 | 生产已部署但当前为模拟盘，未配置官方券商网关 | 交易终端可完整模拟成交；配置 `BROKER_GATEWAY_*`、`ALLOW_LIVE_TRADING=true` 后启用实盘 |
| 2026-10-20 | 实盘托管需要价格、券商和合规二次授权 | 托管默认关闭；需 `ALLOW_LIVE_CUSTODY=true` 且界面输入 `ENABLE CUSTODY` |
| 2026-12-18 | UGOS 不允许同名 Compose 项目原位更新，删除接口也存在异步残留；多个旧项目共享 `docker-compose.yaml` | 当前生产项目为 `market-trace-v6-v261f`、容器 `mt6-app-v261f`；`market-trace-v6-v260f` 保持停止用于回滚 |
| 2026-12-08 | 当前 Tushare Token 无资金流、实时 K 线、实时分钟和公告权限 | 资金流与实时能力继续使用现有来源；日线使用 Tushare，接口失败自动降级东方财富/腾讯 |

## 最近修复

| 日期 | Commit | 修复内容 |
|------|--------|---------|
| 2026-12-18 | `a52b639` | **Go Edition 2.6.1**: 「控制总览 → 主要指数」新增沪深京全市场涨跌/平盘家数，新增 `/api/v1/dashboard.market_breadth`、15 秒缓存与失败缓存降级、移动端紧凑布局；Go 全量/race 与 Python 328 项测试通过；NAS 健康检查返回 `ok / 2.6.1`，线上资源与页面实测通过 |
| 2026-12-08 | — | **Go Edition 2.6.0**: 新增 NAS 内置 600590 监控循环，按 30 分钟对齐、交易日/交易时段过滤，自动联合行情、技术面、资讯和公告生成明确信号，经 notify 应用 `7` 推送企业微信“行情监控助手”；推送失败会在服务日志留痕 |
| 2026-12-08 | `d89307f` | 东方财富实时报价出现间歇 EOF 时自动降级腾讯实时报价，按实际来源显示 `tencent-live` 或 `mixed-market`；监控任务因此避免因单一报价源抖动误判为陈旧数据 |
| 2026-12-08 | — | **Go Edition 2.5.0**: 新增 `mt6-monitor` 个股监控 CLI，联合 Tushare/东方财富行情、东方财富资讯和公告、技术评分与数据质量，输出明确 `BUY / SELL / HOLD`；重大负面事件风险否决，普通新闻不单独触发买入，资讯失败/行情陈旧强制 `HOLD`；增加 A 股时段与 Tushare 交易日过滤，为 600590 每 30 分钟监控提供稳定命令 |
| 2026-12-08 | — | **Go Edition 2.4.1**: 接入 Tushare 日线主源，按每日涨跌幅重建连续价格以避免 `adj_factor` 每小时 1 次限频；保留 `adjustment=return_continuous` 标识，K 线按 Tushare → 东方财富 → 腾讯降级；健康检查新增 K 线主源配置、最近来源、最近成功与降级错误。有效 Token 仅写入本地 `600` 凭据和 NAS `env`，不进入 Git。Go、race、vet 与 Python 328 项测试通过；NAS `/health` 返回 `ok / 2.4.1`，600590 诊股实测走 `tushare-daily`，Web `v2.4.1` 资源验证通过 |
| 2026-12-08 | — | **Go Edition 2.4.0 / Phase 0**: 新增统一行情质量契约（来源、数据时间、接收时间、延迟、陈旧、完整度）及分钟指标、市场环境、公告事件、提醒数据结构；东方财富报价读取 `f124` 源时间；日线在收盘前剔除当日未完成 K 线；陈旧报价不参与风控宽度和 RAI，陈旧/样本不足分析强制 `HOLD` 且置信度为 0；决策审计持久化数据谱系与规则版本；`/health` 和 Web 展示最近成功、数据时间、延迟与完整度。Go 测试、race、vet 与 Python 328 项回归通过；NAS 内部实测 `/health` 返回 `ok / 2.4.0`，Dashboard 与 600590 诊股返回完整数据质量字段，Web `v2.4.0` 资源验证通过 |
| 2026-12-08 | — | 新增实时行情与盘中决策开发计划：明确 V6 为长期唯一分析系统，600590 脚本为临时适配器；规划统一数据契约、分钟结构、市场宽度、公告风险、穿越去重、回测和分阶段验收；记录 Tushare 2000 积分套餐的覆盖范围与独立权限成本。本次为文档变更，不涉及运行时代码和部署 |
| 2026-10-20 | — | **Go Edition 2.3.0**: 新增微信开放平台网站应用 OAuth 扫码登录（`snsapi_login`），支持授权 state 防重放、code 换 token、读取微信昵称/UnionID、首次登录自动创建本地账户、回调建立会话；无配置时明确禁用，应用内设备扫码保留为备用。自助注册、微信首次登录和应用内扫码创建的非管理员账户默认无交易权限，需管理员显式开启；实盘仍受券商网关与托管开关约束。Go 测试 37 项、Python 回归 328 项通过；已部署 NAS `GGUG`，`/health` 返回 `ok / 2.3.0` |
| 2026-10-20 | — | **Go Edition 2.2.0**: 扫码登录从官方 OAuth 通道改为应用内设备授权。桌面生成一次性二维码，手机登录后确认，桌面通过随机轮询凭证取得同一账户会话；二维码 3 分钟过期、单次消费、审计留痕。扫码会话继承账户交易权限；实盘仍受券商网关与托管开关约束。Go 测试 36 项、Python 回归 328 项通过；已部署 NAS `GGUG`，`/health` 返回 `ok / 2.2.0` |
| 2026-10-20 | — | **Go Edition 2.1.0**: 新增本地账户注册/登录、Argon2id 密码哈希、HttpOnly 会话、登录限流、管理员用户管理与改密；新增官方 OAuth/OIDC 扫码登录通道（未配置时禁用）；新增模拟券商账户、买卖/限价/撤单/持仓估值；新增签名 HMAC 的官方券商网关客户端、实盘与托管双重开关；托管引擎支持评分阈值、置信度、单笔金额、每日去重和竞价时段限制；新增交易终端、托管交易、用户管理 UI；K 线增加腾讯前复权备用源。Go 测试 32 项、Python 回归 328 项通过；已部署 NAS `GGUG` Docker，`/health` 返回 `ok / 2.1.0` |
| 2026-10-20 | `567621b` | **Go Edition 2.0.0**: 新增 `cmd/mt6` + `internal/*` 标准库 HTTP 服务；东方财富实时指数/自选行情与 140 日 K 线；MA/RSI/MACD/KDJ/ATR/布林带/量比/支撑阻力；可解释评分、动作、置信度、风险；JSON 原子持久化自选/决策/审计/风控/策略；Bearer + HttpOnly Session 鉴权；`go:embed` 内嵌响应式前端。UI 按参考授权中心重做为深松绿侧栏、浅灰工作面、白色名单栏和移动端抽屉。Dockerfile 改为多阶段 Go 构建，原 Python Dockerfile 保留为 `Dockerfile.python`；Go 测试 16 项、Python 回归 328 项全部通过 |
| 2026-08-04 | — | 静默错误专项修复续(19项中/低危): ATR不足返None/量能均值0不恒真/凯利无真实统计→data_insufficient/parity波动率≤0→None/trace方向强度加权/paper缺价跳过估值+无confidence不自动买/RSI小样本(2倍周期)/回测vol_up不足为False/sharpe等样本不足保持None+score安全/rolling加sample_ok/扫描vol_ratio分母0→None+降级不排序/macro全因子缺失→DEGRADED+data_complete/布林position None/KDJ伪中性→None/position横盘跳过; 版本 1.3.7→1.3.8; 新增 test_silent_fixes.py 19项 (328 total) |
| 2026-08-04 | — | 同类静默错误专项修复(5项高危): ① strategies._calc_rsi/_calc_ma 数据不足不再返回伪中性 50/现价冒充均线, 改返 None + analyzer 长度防护(前端已兼容显示"—") ② 顶背离 strength 由幅度计算(0.7 硬编码→真实值), 阈值统一 DIVERGENCE_MIN_STRENGTH=0.5 供 risk/chief 共用(critical 强制平仓规则重新可触发) ③ 回测结果 MIN_TRADES_FOR_RESULT=5 笔才收录排名(1 笔 0%/100% 胜率不再污染) ④ analyzer 宏观缓存缺失 RAI=None 不再兜底 0.5 进 LLM, prompt 标注「宏观数据缺失」 ⑤ risk_agent/chief_decision RAI None 传播防护(修 None>0.65 TypeError); 版本 1.3.6→1.3.7; 新增测试 7项 (309 total) |
| 2026-08-04 | — | RAI 算法修复: (1) bug-板块数据缺失时 0.5 兜底不再参与 40% 权重(全红被稀释成 0.8 的问题), 缺失因子自动重分配权重; (2) 新增位置因子 position(指数近一年高低分位 0.7+MA20 偏离 0.3), 低位反弹时抑制 RAI 虚高; (3) 判读升级: 低位+高RAI→「低位强势反弹-右侧机会」, 高位+低RAI→「高位走弱-警惕回落」; 版本 1.3.5→1.3.6; 新增测试 11项 (302 total) |
| 2026-08-04 | — | RAI 卡片未对齐修复: 左栏 2 列 grid 中跨双列卡(大盘指数/持仓)造成 RAI 右侧空洞错位; 重排卡片 DOM 顺序(RAI+Agent 并排→大盘→持仓→AI决策链+风控) + grid-auto-flow:dense 防空洞; 版本 1.3.4→1.3.5 |
| 2026-08-04 | — | Web 结构重组: 大屏双栏仪表盘(左 400px 监控卡片 2 列+密集卡跨双列 / 右 数据面板) + 主 Tab 导航置顶 sticky(两套 tab 体系合并为 11 tab 带分组分隔线) + toolbar-links 移除 + 移动端单列/横向滚动; 原生 JS 零改动(id/事件全保留); 版本 1.3.3→1.3.4 |
| 2026-08-04 | — | Web UI 视觉重构: 深空蓝黑金融终端风 — 背景径向渐变+顶部品牌光带+卡片内高光/悬浮光晕+tab 渐变高亮+表格/按钮/滚动条/模态/扫描区系统性打磨; 纯 CSS 强化(类名全保留) + scan-section 容器; 版本 1.3.2→1.3.3 |
| 2026-08-04 | — | Web 登录/登出入口: header 工具栏新增认证状态区, 认证启用时显示「登录」链接(/login)或「登出」按钮; 登录态由服务端注入(api/kline.py _get_dashboard_html 渲染 {{AUTH_STATE}}) + 新增 POST /logout 清 cookie; dev_server 兼容替换; 版本 1.3.1→1.3.2; 新增 test_auth.py 4项 |
| 2026-08-04 | — | Web 多 Tab 显示异常修复: 根因=API_TOKEN 占位符(your-*)被当作真实 token 启用认证, 浏览器未登录全部 API 401 被静默渲染成「暂无数据」; 修复: deps.py 占位符归一化为未配置(与 S3 语义一致) + shared.js 401 自动引导 /login; 版本 1.3.0→1.3.1; 新增 test_auth.py 4项 |
| 2026-08-03 | — | 安全审查修复: S1 dev_server路径遍历403 + S2 /login登录流程(替换无条件发cookie) + S3 启动API_TOKEN预检 + compare_digest防时序攻击 + 默认无认证警告; P1: 无Redis模式判空/Chief通知接线(notifier+symbol+price)/MACD-None不崩溃/凯利除零; 顺手: watchlist非法JSON 400 / bus health_check_interval / stdout日志脱敏 / env加载 / 版本残留1.1.8→1.3.0 / env.example重复变量 / GitHub链接; 新增 test_auth.py 9项 + 修复测试 4项 (284 total) |
| 2026-07-14 | `535b914` | 全模块评估+7项P1修复: 统一技术指标/Scanner并发/版本1.2.0/prefetch httpx/前端拆分/粗筛去重/dev_server补全mock |
| 2026-07-01 | `1893cd1` | 风控等级卡死修复: get_risk_state()增加_auto_heal自愈 + main.py小时级定时clear_daily_counters |
| 2026-07-01 | `e5af383` | 涨跌家数补充科创板(sh688xxx)+涨跌颜色按国内习惯(红涨绿跌) |
| 2026-06-25 | `09adc2f` | 代码审查修复7项: P1 _dummy_decision NameError / P3 ATR去重 / P4 asyncio规范 / P5 日志更新 / P7 API速率限制 / P8 env替换 / P10 httpx复用 + 42个新测试(237 total) |
| 2026-06-23 | `85b110d` | 恢复switchTab的scrollIntoView: tab-panel在页面底部, 去掉滚动导致内容加载但不可见 |
| 2026-06-23 | `5e33f33` | 健康检查/状态详情/系统日志/帮助4标签移至右上角诊股输入框上方工具栏 |
| 2026-06-23 | `7a86250` | 新增大盘指数+涨跌家数+全局时间北京时区修复+指数卡片5列丰富布局(代码/价格/涨跌额/涨跌幅/成交量) |
| 2026-06-22 | `d359ae2` | 纸上交易三连修: warning不强制WAIT + HOLD日志可见 + 高价股允许单股买入 + 文件持久化 |
| 2026-06-22 | `3daf967` | 决策动作+风控等级汉化: BUY→买入/SELL→卖出/HOLD→持仓观望/WAIT→等待/critical→危险 |
| 2026-06-22 | `e0193d8` | AGENTS.md 强化Web双实测规则: 前后端分离, 各自验证后再交付 |
| 2026-06-22 | `c0b0bcc` | 策略灵敏度调整：7策略阈值放宽, NAS实测BUY正确返回 |
| 2026-06-22 | `5a0b9eb` | 诊股趋势修复: ma60回退 + 策略检测异常日志 |
| 2026-06-22 | `51583fb`, `12556e2` | LLM降级崩溃诊断 + 修复诊股永远HOLD |
| 2026-06-22 | `7e74cf0`, `a8c4500` | AGENTS.md 强化收尾自检 + WebUI 28项优化 |
| 2026-06-18 | `f72903a` | 4项架构整改：共享决策引擎/双路径风控/多LLM共识/Agent结论注入 |
| 2026-06-18 | `f658607` | WebUI 帮助指南 LLM 回退链更新为七级 |
| 2026-06-18 | `085f3ff` | 统一版本号 1.1.8 + AGENTS.md NAS 部署步骤修正（tar+ssh） |
| 2026-06-18 | `7fdf883` | 修复 `_clean_json_content` 数组截断 bug（3处修复） |
| 2026-06-18 | `4221065` | 补充 `_clean_json_content` 专项测试（8个场景） |
| 2026-06-18 | — | 精简 LLM 回退链：5+1（移除 MiniMax/glm-4-plus 收费模型） |
| 2025-06-18 | `c5731da` | 添加 AGENTS.md，规范 AI 会话启动/结束流程 |
| 2025-06-18 | `fbce5cd` | 移除 minimax 收费大模型 senary，保留小模型 quinary |
| 2025-06-17 | `724d8f8` | Claude Opus 审查收尾：TTL延长/KDJ递推平滑/测试清理/dockerignore |
| 2025-06-17 | `d4056fe` | 15项代码审查修复 |
| 2025-06-17 | `7e06786` | Tab 切换后自动滚动 + 卡片点击跳转到对应 Tab |
| 2025-06-17 | `7dec35e` | 持仓列表改为新浪实时价格优先，K线缓存降级兜底 |
| 2025-06-17 | `28289ef` | 帮助 Tab 缺失 fetcher 导致无法显示 |
| 2025-06-16 | `b46ef94` | WebUI 新增帮助 Tab，系统使用指南 |
| 2025-06-16 | `fd0dac0` | 路由顺序修正 + Smart Scan 增加 checked 追踪 |
| 2025-06-16 | `3fcf74d` | 全市场扫描用 Sina 批量补全实时价格 |

## LLM Fallback Chain

Go 2.0.0 的诊股与风控为确定性规则引擎，不调用 LLM；以下链条仅保留给 Python 回滚版本。

```
primary    → deepseek-chat        (DeepSeek)
secondary  → deepseek-reasoner    (DeepSeek 推理)
tertiary   → gemini-2.5-pro       (Gemini Key1)
quaternary → gemini-2.5-pro       (Gemini Key2 备胎)
quinary    → glm-4-flash          (智谱免费)
senary     → THUDM/GLM-Z1-9B-0414  (硅基流动免费)
septenary  → ernie-speed-pro-128k    (百度千帆免费)
fallback   → RuleBasedAnalyzer    (纯规则)
```

已移除：abab6.5s-chat（MiniMax 无免费模型）、glm-4-plus（智谱收费）

## 部署

- 端口: `19377`
- 当前 Compose 项目: `market-trace-v6-v261f`
- 容器名: `mt6-app-v261f` (docker-compose)
- 旧 Compose 项目: `market-trace-v6-v260f`，当前停止并保留用于配置回滚
- 主运行版本: Go 2.6.1
- 数据源: Tushare 连续日 K 主源 + 东方财富实时行情（含沪深京全市场涨跌家数）；东财/腾讯日 K 降级
- 数据目录: `data/go/state.json`
- Python 回滚镜像: `Dockerfile.python`
- NAS: 绿联 `GGUG`（SSH 别名 `ggug`），项目路径 `/volume1/docker/market-trace-v6`
- Compose 文件: `docker-compose.yml`
- 当前交易模式: 内置模拟盘（`paper`）
- 健康检查: `http://10.10.10.130:19377/health`

## 测试

```bash
go test ./...
go test -race ./...
python3 -m pytest tests/ -v
```
