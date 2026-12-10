# AGY Switch

Antigravity 桌面端（2.0）多账号与 GCP 项目一键切换工具，基于 [MyGo](https://mygo.run) 构建：Go 后端 + WebView2 界面，单个 exe 即可运行。

在本地加密保存多份登录档案，一键完成账号或 GCP 项目切换；全程仅读写本机凭据，不联网、不上传任何数据。

## 功能特性

- **识别实际登录**：读取 Windows 凭据及桌面端、CLI 的降级文件，按最后写入时间选择当前状态；手动登录后自动刷新，匹配不上时显示“未保存的账号”。
- **一键切换账号 / 项目**：将当前账号刷新后的最新 Token 回存至对应档案并写入目标凭据，按桌面端与 `agy` CLI 的运行状态分别处理：
  - **均未运行**：零弹窗直接切换，不会强行启动桌面端。
  - **仅桌面端运行**：确认后关闭并重启桌面端。
  - **有 `agy` CLI 运行**：弹窗选择「不关闭 CLI，直接切换」（默认）或「关闭 N 个 CLI 会话并切换」；桌面端若同时运行会自动重启。保留运行中的 CLI 时，新开会话立即使用新账号，旧会话刷新 Token 时可能写回旧账号。
  - **进程状态未知**：按三按钮弹窗确认是否关闭 CLI 并继续。
- **无损换号（登录新账号）**：自动备份当前登录并仅清除本机登录状态，随后打开桌面端登录页；不调用服务端注销接口，避免已保存档案中的 Token 被吊销。
- **防丢防覆盖保护**：
  - 切换和「登录新账号」时，未保存的登录自动另存为`自动备份-<邮箱前缀>`（同名时追加 `-2` 等序号），不会写进上次选择的账号档案。
  - 每个档案提供 **强制切换**：忽略当前登录的读取或备份失败，直接写入目标档案。无法备份时会明确提示；进程关闭和 ADC 冲突检查仍然有效。
  - 同名档案仅允许更新同一邮箱与 GCP 项目，防止误覆盖其他账号。
  - 检测到启用 ADC（`enable_adc`）自动登录时，拦截无 ADC 的冲突切换。
- **本地加密存储**：档案使用 Windows DPAPI 加密，绑定当前 Windows 登录账户，跨机无法解密。
- **截图隐私模式**：点击右上角 **隐藏账号** 可将邮箱、档案名与 GCP 项目 ID 替换为模糊占位符，悬停单行可临时查看。

## 使用说明

### 1. 保存当前账号

1. 在 Antigravity 中正常完成登录（个人账号，或选好 GCP 项目 / License）。
2. 打开 **AGY Switch**，点击底部 **保存当前**，输入档案名称并回车保存。

### 2. 添加新账号

1. 点击底部 **登录新账号**：工具会自动备份或回存当前账号最新 Token（有 `agy` CLI 运行时会询问保留或关闭）、清除本机凭据并打开 Antigravity 桌面端登录页。
2. 在 Antigravity 中登录另一个账号。
3. 回到 **AGY Switch** 点击 **刷新**，确认识别到新账号后，点击 **保存当前** 另存为新档案。

### 3. 日常切换

在档案列表中点击目标账号右侧的开关即可切换（原「设置」中的“切换时自动关闭并重启 Antigravity”选项已删除，改为按实际进程状态自动决策）：

- **桌面端与 CLI 均未运行**：直接完成切换，不启动桌面端。
- **仅桌面端运行中**：确认后关闭并重启桌面端。
- **有 `agy` CLI 运行中** / **进程状态未知**：弹窗选择「不关闭 CLI，直接切换」或「关闭 CLI 会话并切换」（若桌面端同时运行会自动关闭并重启）。选择不关闭 CLI 时会给出提示，未关闭的旧会话刷新 Token 时可能写回旧账号。

当前登录没有保存过也可直接切换或点「登录新账号」，工具会自动备份。当前凭据读不出来或备份失败时，可点击目标档案的 **强制切换**。启动和定时刷新只读登录状态，不会自动恢复上次账号。

桌面端和 CLI 共享登录凭据；旧会话可能回写刷新后的 Token。在 CLI 手动登录后，已有桌面端或其他 CLI 会话需要退出后重开，才能使用新登录。工具只在用户主动切换、换号或点击「启动 / 重启」时按选择处理相关进程，不会因状态刷新自动终止会话。

### 4. 调试模式

在「设置」中打开 **以调试模式启动 Antigravity**。设置会保存到本机，正常启动、切换账号（桌面端原本开着时）和登录新账号后的重启都会沿用。点击旁边的 **启动 / 重启** 可立即应用（仅重启 Antigravity 桌面端，不影响 `agy` CLI）；重启前请先结束桌面端正在运行的 Agent 任务。

开启时会使用 `--remote-debugging-port=0 --remote-debugging-address=127.0.0.1`，端口由系统分配且仅允许本机连接；关闭后下次启动不再添加调试参数。

> **注意事项**
> - **切勿在 Antigravity 内点击「退出登录」**：客户端自带的退出会向服务器注销会话，导致已保存档案中的 Token 失效。换号请始终使用本工具的 **登录新账号**。
> - **切换前检查运行状态**：顶栏会分别显示桌面端与 CLI 运行状态。桌面端运行中切换会关闭并重启桌面端，请先确认桌面端没有正在执行的 Agent 任务；CLI 运行中可选择保留，避免中断终端或 Agent 会话。
> - **会话有效性**：「当前」标记基于本机凭据比对，不代表服务端会话一定有效；若凭据已过期或被撤销，在 Antigravity 中重新登录并保存即可更新档案。
> - **ADC 模式**：「设置」中的 *保存时包含 ADC 文件* 仅在使用 `gcloud` 应用默认凭据（`application_default_credentials.json`）登录时需要开启，个人账号无需勾选。

## 数据存储与路径

| 用途 | 路径 / 位置 | 说明 |
| :--- | :--- | :--- |
| 账号档案 | `%LOCALAPPDATA%\agy-switch\profiles\` | Windows DPAPI 加密存储 |
| 本机凭据 | Windows 凭据管理器 `gemini:antigravity` | 用户名固定为 `antigravity` |
| 降级凭据文件 | `%USERPROFILE%\.gemini\jetski-standalone-oauth-token` | 切换或换号时自动同步清理 |
| CLI 降级凭据文件 | `%USERPROFILE%\.gemini\antigravity-cli\jetski-cli-oauth-token` | 与 Windows 凭据按时间比对；切换时清理 |
| 启动错误日志 | `%LOCALAPPDATA%\agy-switch\startup.log` | 仅记录启动诊断信息，不含账号 Token |
| WebView2 缓存 | `%LOCALAPPDATA%\agy-switch\webview-user` | 管理员模式使用 `webview-admin` |
| 启动设置 | `%LOCALAPPDATA%\agy-switch\launch.json` | 调试模式开关，默认关闭 |

卸载时直接删除 `agy-switch.exe` 与 `%LOCALAPPDATA%\agy-switch` 目录即可，不影响 Antigravity 本身。

## 构建与发布

### 技术栈

| 部分 | 实现 |
| :--- | :--- |
| 桌面框架 | [MyGo](https://mygo.run)（`github.com/egoist/mygo`，`mygo-cli` / `mygo-runtime`） |
| 后端 | Go（凭据读写、DPAPI 加密、进程检测与重启） |
| 界面 | 系统自带的 Microsoft Edge WebView2；`index.html` 由 Vite 构建，`public/bridge.js` 把界面的调用转发给 Go 后端 |

### 环境要求

- Windows 10/11 x64，已安装 WebView2 Runtime
- [Go](https://go.dev/dl/) 1.27 及以上（具体版本以 `go.mod` 为准）
- [Bun](https://bun.sh)（安装前端依赖、运行 `mygo` 命令）
- Node.js 24（运行 `scripts/test-ui.mjs` 界面回归测试）

### 本地开发

```powershell
# 安装前端依赖（含 mygo-cli）
bun install

# 生成本地 MyGo 绑定 src/mygo.ts（由 Git 忽略）并检查前端构建
bun run generate
bun run build:web

# 开发模式：启动 Vite 开发服务器并在 MyGo 窗口中运行，前端修改热更新
bun run dev

# 测试
go test ./...
node scripts/test-ui.mjs
```

### 本地编译与安装

```powershell
# 1. 生成应用图标 assets/icon.png（首次构建或修改图标后执行）
node scripts/gen-icon.mjs

# 2. 编译 Release 版本（产物：build\windows-amd64\AGY Switch.exe）
$env:CGO_ENABLED = '0'
bun run mygo build -platform windows/amd64 -skip-installer

# 3. 在普通用户 PowerShell 中发布并启动（请先关闭已运行的 AGY Switch）
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/publish.ps1 -Launch
```

发布后的可执行文件位于：`%LOCALAPPDATA%\Programs\agy-switch\agy-switch.exe`。

### 打包分发版 ZIP

在普通用户 PowerShell 中执行以下命令。脚本从 `mygo.config.ts` 读取版本号，用 `mygo build` 编译（内部使用 `go build -trimpath`，不写入本机源码路径），确认 exe 中不含本机用户目录后，生成便携分发包 `dist\AGY-Switch-<版本>-win-x64.zip`（内含 `agy-switch.exe` 与 `使用说明.txt`）：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/package.ps1
```

`mygo build` 会先执行前端构建并清空 `dist\`，之前生成的 ZIP 也会被删除；已经编译过时，可加 `-SkipBuild` 只重新打包。

### 构建说明与故障排查

- **完整性级别（Mandatory Integrity Control）**：若在低权限沙箱中执行编译，产物会带有 `Low Mandatory Level` 标签，直接运行将无法写入用户目录（或触发 `0x800700AA` 错误）。因此必须通过普通用户 PowerShell 运行 `scripts/publish.ps1` 或 `scripts/package.ps1` 重建正常权限的可执行文件。
- **启动诊断**：若无法启动，请查看 `%LOCALAPPDATA%\agy-switch\startup.log`。可用 `scripts/diagnose-start.ps1 -LoginOnly` 将只读登录状态摘要写入 `build\diagnostics\normal-login-diagnostic.json`，检查已安装版本时加上 `-Published`。摘要仅记录认证类型、档案数量、进程状态和错误类别等信息。

### GitHub Actions 自动发布

将 `mygo.config.ts` 中的 `version` 更新为新版本，再推送对应的 `v<版本>` 标签：

```powershell
git tag v0.1.1
git push origin v0.1.1
```

工作流会检查标签与版本一致，安装 Go（按 `go.mod`）、Node.js 24 与 Bun，依次执行 `bun install --frozen-lockfile`、`bun run generate`、前端构建、`gofmt` 检查、`go vet ./...`、`go test ./...` 和 `node scripts/test-ui.mjs`，再用 `scripts/package.ps1` 构建 Windows x64 便携包，并发布到 [Releases](https://github.com/BionicMagua/agy-switch/releases)。附件包括 ZIP 和 `SHA256SUMS.txt`；使用仓库自带的 `GITHUB_TOKEN`，无需额外配置密钥。

## 致谢

界面排版与视觉设计参考了 [Magpie](https://github.com/yetone/magpie)（MIT License）。
