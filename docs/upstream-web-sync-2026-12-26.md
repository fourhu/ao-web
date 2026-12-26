# ao-web 上游同步记录 · 2026-12-26

Web 和配套 Daemon 固定在 [8b23dfa678](https://github.com/OrchestratorInc/agent-orchestrator/commit/8b23dfa678f9b2d75a950aee1cc8bea90c1548ab)。该快照的前端版本号仍为 0.16.2，包含 [v0.16.2 正式版](https://github.com/OrchestratorInc/agent-orchestrator/releases/tag/v0.16.2) 之后的开发改动。前端目录沿用原名，实际版本见 [UPSTREAM-COMMIT.txt](../official-renderer-v0159/UPSTREAM-COMMIT.txt)。上一个 Web 快照是 [95b52ec6fa](https://github.com/OrchestratorInc/agent-orchestrator/commit/95b52ec6fa17f17c3ce8fb27769705e314809e4c)；下表 19 项仍来自该快照之前的开发分支，正式版标签本身不含这 19 项。

## 95b52ec6fa → 8b23dfa678

只合并这两个已提交对象之间的差异，不含上游工作区未跟踪文件。本地 V1/V2、Pi、登录、队列和默认禁止外发的策略保留。

| 上游提交 | 处理 |
| --- | --- |
| `4e4579afff` 键盘焦点环 | 合并渲染器。CSS 只在键盘移动焦点后画环，不改网络。 |
| `7c66c891ab` 全屏内共享 tooltip | 合并。tooltip 挂到当前全屏元素，仍是页面内 DOM。 |
| `5e4ee3ff87` popover 边缘 | 合并。 |
| `19dfc8f8c6` 23 处原生 title 改共享 tooltip | 合并。点击行为不变；Coder 模板文档仍走原有 `openExternal`，没有新增默认请求。 |
| `8b23dfa678` 会话内存统计不再逐个检查进程存活 | 只升配套 daemon pin。只读本地描述符，不启停进程，不发请求。 |
| `d946962fc8` 终端窗口缩到全屏程序以下仍保持运行 | 只升 daemon pin。改动在 Windows ConPTY，限制滚动边距，避免模拟器越界。 |
| `71d92f98b1` 断电后 `running.json` 为空仍能启动 | 只升 daemon pin。非法 JSON 视为没有已记录的 daemon，不改鉴权或外发。 |
| `4353199539` Perplexity 安装器本地路径 | 只升 daemon pin。增加本机二进制搜索路径，不下载。 |
| `acd45d4ef9` 手机模型选择器切换账号 | 不引入。`packages/mobile` 和对应设计文档保持原状，Web 不提供手机配对、Cloud 登录或远程控制。 |

冲突两处都不重叠，已同时保留：首次引导在 `VITE_AO_WEB=1` 时跳过云端签到；设置测试仍要求即使上游打开 Cloud，Web 也只显示本地页。隐藏按钮不是隐私边界。启动脚本仍默认关闭 Cloud、遥测、崩溃上报和 harness 更新检查，并拒绝带已配对手机的数据目录。

这次增量没有新增默认外发。重建后的页面 CSP 仍是同源：`connect-src`、`frame-src` 和 `media-src` 不包含云端或遥测主机。配套二进制版本为 `0.16.2-web.8b23dfa678`，提交与 pin 相同。

## 启动和切换

在项目根目录执行以下命令，用独立数据库试用，浏览器打开 [本地 Web](http://127.0.0.1:8090/)。

```bash
AO_DATA_DIR="$HOME/.ao/web" bash scripts/run-synced.sh --foreground --no-password --agent codex --web-port 8090
```

- 首次运行从本地上游仓库或 GitHub 获取固定提交并编译，缓存于项目下的 `.cache/ao`。需要 Go 1.27.5、Git、Python 3、Node 和 npm。Pi Chat 另需 Bun。不会覆盖全局 ao 或 pi-acp。
- 去掉 `--no-password` 恢复登录。免密模式仅用于可信单用户本机，所有本机进程都可以访问，勿转发端口。
- 新数据库默认使用 Chat。打开“设置 → 常规 → 高级”可在 V1 项目和 V2 Orchestrators 之间切换。V2 使用同一数据库，切回 V1 不会回滚数据库迁移。
- 使用已有数据前先停旧 Daemon 并备份整个数据目录。启动新版会执行上游迁移。试用命令使用独立目录，因此看不到原会话。用旧版 Daemon 的 `--reuse-existing` 无法启用新增的后端逻辑。

## 同步范围

以下合并项随整份源码进入 Web 和配套后端。自动插话、队列处理和用户优先调度已采用新版语义。Web 仍走同源接口，不向 PTY 注入 Chat 消息。

| 功能 | 上游合并项 |
| --- | --- |
| V2 Bots、项目身份与仓库、创建或恢复 Orchestrator Chat、右侧会话标签和子代理、优先回答用户、回复排序 | #12754、#12872 |
| 活跃轮次回复自动 Steer、空闲时立即发送队列消息、队列面板留白 | #12990、#9914、#12718 |
| Reminders / Watches，按回复和侧栏查看、取消跟踪，另有例行任务列表与暂停 | #12774 |
| 消息来源、派单说明折叠、跨日日期 | #12775、#12748、#10006 |
| 全屏浏览产物、根目录文件行号链接、工作树就绪后加载文件 | #12680、#9883、#13005 |
| 模型加载提示、设置整行操作、点击外部关闭输入建议、时间线悬停 | #8887、#13086、#12816、#12973 |
| 删除图片同步移除附件、粘贴链接补空格、审批卡片回车去重 | #12717、#12131、#10020 |

浏览器保留 Host、Origin、登录、代理选择和第三方网络开关。已知可能送达的消息保留本地投递记录，显示核验提示并禁止盲目重试。Electron、手机配对、远程控制和 Cloud 登录继续由原生客户端负责。

## Pi Chat 验证

- 使用项目内的 `@victor-software-house/pi-acp@0.17.1`。机器上另一个同名的 0.0.x 包不能凭命令名判断兼容性。
- 真实 Web、Daemon、Pi ACP 和本机模拟模型完成了独立会话收发、重启后读取历史、浏览器再次发送和重复消息 ID 去重。没有使用真实模型密钥。Daemon 返回的 Pi Chat 模式仅有 `bypass-permissions`，工具可以直接执行，使用前请确认工作区可信。`--pi-approve` 仅涉及项目资源信任。
- V2 要求主 Orchestrator 禁止直接编辑文件。Pi 缺少审批通道，实测即使配置免审批，异步启动也会失败。建议用 Codex 协调，Pi 做普通 Chat 或 Worker。Pi 不支持把运行中的 TUI 原地交接为 Chat。

## Web 回归记录

测试使用本地独立数据目录、空白用户配置、本地 Git 仓库和只返回文本的模拟模型。浏览器为 Playwright Chromium，链路包含实际 Go 嵌入页面、配套 Daemon 和 Pi ACP。测试不会调用真实模型。脚本会自行创建并清理测试目录、进程和会话。

| 场景 | 实测结果 |
| --- | --- |
| 登录与免密 | localhost 和 127.0.0.1 均能登录、刷新、退出。退出后会话 API 返回 401。免密模式直达界面。 |
| Pi 独立 Chat 和项目产物 | 选择 Chat 时明确请求 Chat，收到不支持审批的响应后提示风险。用户确认后才以免审批方式启动。 |
| 排队与插话 | 模拟慢回复期间发送下一条，验证空闲后投递、手动 Steer、五次输入顺序和次数，刷新后回复可见。 |
| V1 与 V2 | 设置开关可往返，旧的 V1 TUI 项目在 V2 侧栏显示状态，跳过不存在的 Chat 历史。重启 Web 后可重新查看 Chat。 |
| 目录与项目 | 输入本地路径后直接选用该目录。无效路径不会选中旧目录。有本地 origin 和默认分支的项目可以启动 V1 协调器。 |
| 设置与常用页面 | 打开常规、智能体、通知、听写、快捷键、搜索、自动化和产物。未授予麦克风权限时听写页可以打开。创建并暂停测试自动化。花费报表返回 200，390 像素宽度下该页面无整页水平溢出。 |

第二轮完整渲染器测试共运行 1,020 个文件，19,616 条通过，3 条失败。其中两条是测试进程运行期间新增的 Pi 产物确认用例，另一条检查异步聚焦。更新后在新进程中重跑 15 个相关文件，1,147 条全部通过，包含上述三条。重新构建了嵌入资源，CSP 和资源引用检查、TypeScript、Go vet、Go 竞态检测和浏览器静态预览检查均通过。

### 边界

- Pi 免审批能直接执行命令和改文件。V1 的项目协调器与普通 Worker 有不同的启动入口，Pi 项目协调器仍可能进入终端。V2 主协调器建议使用 Codex。
- macOS 上 Pi ACP 的后台标题生成曾在较长的数据目录下握手失败。短路径测试成功。建议使用短路径，特别是后台会话的 Unix socket 路径已经接近系统长度限制时。不要直接移动正在使用的数据库。
- 未连接付费模型、远程 GitHub、Cloud 或真实麦克风。未执行定时任务到期触发、真实多智能体接力、长时间断网恢复、跨浏览器和 Docker 验收。报告只覆盖表中列出的操作。

## 可复查的验证

```bash
bash scripts/verify-embedded-ui.sh
AO_WEB_BROWSER_TEST=1 go test -count=1 -race ./...
go vet ./...
python3 scripts/run-daemon_test.py
python3 scripts/refuse-mobile-pairings_test.py
(cd official-renderer-v0159/frontend && npm run typecheck)
(cd official-renderer-v0159/frontend && npx vitest run --maxWorkers=5 src/renderer vite.renderer.config.test.ts)
# 准备配套 Daemon 和 Pi 适配器，打印帮助后退出
bash scripts/run-synced.sh --help
# 需要安装 Playwright Chromium 和 Bun
node scripts/web-regression.cjs
```

本次测试使用隔离目录。验证了 V2 开关持久化、项目创建、提醒和例行任务列表、Pi 对话以及前端和上游后端的定向测试。未用真实云端账号执行完整多代理任务。Linux amd64 Daemon 已交叉编译，整套 Docker 镜像尚未运行。
