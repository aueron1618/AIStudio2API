# 开发与贡献

AIStudio2API 使用 Go 调用 Google AI Studio 的 MakerSuite 私有协议，由 Vue 3 管理端展示账户、模型、冷却和请求状态。协议编码、流式解码、账户调度和公开适配都在 Go 进程内完成；默认 `WAA_BACKEND=spidermonkey` 由进程内 SpiderMonkey 生成官方 proof，Go HTTP 发送请求。可选 Camoufox 后端在固定指纹页面中执行 WAA 并通过 XHR 发送受保护请求；浏览器登录和浏览器 Cookie 验证也使用 Camoufox。

管理监听器、公开 API、账户池、协议运行时和内嵌 Vue 管理端位于同一进程。生成服务是可停止、可重新创建的公开 API 服务实例；原始 JSON+protobuf、WebChannel 与 WAA 格式见 [protocol.md](protocol.md)。

## 1. 环境、首次配置与启动

| 场景 | 必需组件 | 说明 |
| --- | --- | --- |
| Release 运行 | `aistudio2api` | 默认 SpiderMonkey 生成链路不准备浏览器；浏览器登录、浏览器 Cookie 验证或选择 Camoufox 后端时才按需后台准备，无需安装编译器、Node.js 或 Playwright |
| 源码运行 | Go 1.27.5+、CGO、C/C++ 编译器与 SpiderMonkey、libwebp 静态库；推荐 Node.js 24.15/npm 11（也支持 22.18+、24.11+ 或 26+） | SQLite、WAA 与 WebP 都依赖原生编译，不支持 `CGO_ENABLED=0`；Node.js 用 Vite+ 构建前端 |
| Windows Chrome 导入 | Windows amd64、稳定版 Chrome | Go 程序直接读取本机 Profile 的 OAuth/DBSC 材料 |

Windows 用户解压发布包后双击 `aistudio2api.exe`。程序启动后自动打开管理页面，生成服务初始保持停止；账户登录、日志查看和生成服务启停均在该页面完成。

发布式源码运行需要更新前端或 Go 代码时，先结束当前管理进程，再按下面“源码首次启动”的命令构建并运行。Windows 日常开发可使用下面的开发服务器，前端支持热更新。

`start.bat` 仅作为 Windows launcher 保留：等待同目录现有可执行文件退出，原样传递 `setup`、`--cookie-file`、`--cdp`、`-open-ui=false` 等参数，不自动安装依赖或构建，不替代桌面窗口、托盘与更新器。

发布包中的 Windows `aistudio2api.exe`、macOS `AIStudio2API.app` 与 Linux AppImage、deb 为桌面版：

- 启动时窗口先显示启动画面，管理服务就绪后打开管理页面
- 有系统托盘时，关闭窗口后继续运行：Windows 双击托盘图标显示窗口，Linux 单击托盘图标显示窗口，两者右键打开托盘菜单；macOS 单击菜单栏图标显示窗口、右键打开菜单，点 Dock 图标或从“应用程序”再次打开时显示窗口；菜单可显示窗口、在浏览器中打开管理页面、开关开机自启动或退出；Linux 没有托盘宿主时关闭窗口即退出
- 再次启动时唤回已运行实例的窗口；`-open-ui=false` 不打开窗口，有托盘宿主时显示托盘图标
- 页面中的外部链接用系统浏览器打开；拖入窗口的链接与文件由页面中的上传区接收，其余位置的拖放被取消，窗口停留在管理页面
- 数据目录：Windows 为可执行文件所在目录，macOS 为 `~/Library/Application Support/AIStudio2API/`，Linux 为 `~/.config/AIStudio2API/`（设置 `XDG_CONFIG_HOME` 时为其中的 `AIStudio2API/`）；`.env`、`auth/` 与 `runtime/` 都在数据目录中
- Windows 桌面版以 `cmd /c start /wait aistudio2api.exe setup` 的形式运行命令时在该控制台中输入输出，命令行等程序结束后返回
- Windows 在替换运行中的输出文件时可能留下 `aistudio2api.exe~`，它是旧进程占用目标文件期间产生的构建副本

安卓版从源码编译有两种方式，静态库都用 `android-arm64` 目标。

第一种是在 Linux x86_64 电脑上用 NDK r30 交叉编译，编译器为 `aarch64-linux-android26-clang` 或更高的 API 级别。先按 README 的方式三克隆项目并在 `web` 中构建前端，再在项目目录执行，得到的 `aistudio2api` 复制到手机：

```bash
curl -LO https://dl.google.com/android/repository/android-ndk-r30-linux.zip
unzip -q android-ndk-r30-linux.zip -d ~
mkdir -p spidermonkey libwebp
curl -L https://github.com/Mag1cFall/firefox/releases/download/v159.0-aistudio2api.7/spidermonkey-v159.0-aistudio2api.7-android-arm64.tar.gz | tar -xz -C spidermonkey
curl -L https://github.com/Mag1cFall/libwebp/releases/download/v1.6.0-aistudio2api.1/libwebp-v1.6.0-aistudio2api.1-android-arm64.tar.gz | tar -xz -C libwebp
export CGO_CPPFLAGS="-I$PWD/spidermonkey/include -I$PWD/libwebp/include" CGO_LDFLAGS="-L$PWD/spidermonkey/lib -L$PWD/libwebp/lib"
export CC=~/android-ndk-r30/toolchains/llvm/prebuilt/linux-x86_64/bin/aarch64-linux-android26-clang
CXX=$CC++ CGO_ENABLED=1 GOOS=android GOARCH=arm64 go build -o aistudio2api ./cmd/aistudio2api
```

第二种是在手机的 Termux 中直接编译：

1. 执行 `pkg upgrade` 与 `pkg install clang golang git`
2. 克隆项目，把电脑上构建好的前端 `internal/webui/dist/` 复制到同一位置
3. 解压两个静态库并设置 `CGO_CPPFLAGS`、`CGO_LDFLAGS`
4. 执行 `CC=clang CXX=clang++ go build -o aistudio2api ./cmd/aistudio2api`

源码首次启动前，先按 README 配置当前平台的原生编译环境，包括 `CGO_ENABLED=1`、`CC`、`CXX`、`CGO_CPPFLAGS` 与 `CGO_LDFLAGS`，两套静态库的头文件与库路径都需配置，再在同一终端执行：

```powershell
cd web
npm ci
npm run build
cd ..
go run ./cmd/aistudio2api
```

### Windows 开发服务器

以下命令在项目根目录执行，使用 Windows PowerShell 5.1+、Go 1.27.5+ 和 README 所述的 llvm-mingw / SpiderMonkey / libwebp 原生环境，推荐 Node.js 24.15 与 npm 11。命令行开发版不需要管理员权限、Wails CLI 或 WebView2。使用 `npm.cmd` 避免 `npm.ps1` 的执行策略限制，不修改系统执行策略。

本节不依赖私人的 `dev.bat`、`dev.ps1` 或 `vite.local.config.ts`，这些文件不属于发行包。保留这些脚本的本地环境也必须配置 CGO 与原生库；旧脚本若强制 `CGO_ENABLED=0`，不能用于当前源码。

#### 首次启动

在已经配置原生编译环境的终端 A 中运行：

```powershell
npm.cmd --prefix web ci
if ($LASTEXITCODE -ne 0) { throw "npm ci failed" }
npm.cmd --prefix web run build
if ($LASTEXITCODE -ne 0) { throw "Frontend build failed" }
New-Item -ItemType Directory -Path .\data\dev -Force | Out-Null
if (-not (Test-Path -LiteralPath .\data\dev\.env)) {
    Copy-Item -LiteralPath .\.env.example -Destination .\data\dev\.env
}
$env:CGO_ENABLED = "1"
go build -mod=readonly -trimpath -o .\data\dev\aistudio2api-dev.exe ./cmd/aistudio2api
if ($LASTEXITCODE -ne 0) { throw "Backend build failed" }
$env:LISTEN_ADDR = "127.0.0.1:12048"
$env:PREVIEW_LISTEN_ADDR = "127.0.0.1:12050"
$env:AISTUDIO_AUTH_STATES = "auth"
Push-Location .\data\dev
try { & .\aistudio2api-dev.exe -open-ui=false } finally { Pop-Location }
```

前端构建到 `internal/webui/dist/`，后端编译并在前台运行命令行版 `data/dev/aistudio2api-dev.exe`。首次编译需要准备 Go/npm 依赖与原生库；任何安装或构建失败都应停止，不运行旧二进制。离线验收须事先备齐依赖缓存并关闭模块下载，不把缓存缺失误判为源码错误。

后端输出就绪日志后，可以直接打开 `http://127.0.0.1:12048` 使用已构建的管理页面。需要修改 Vue、TypeScript 或样式时，在终端 B 中运行：

```powershell
$env:AISTUDIO_DEV_API_TARGET = "http://127.0.0.1:12048"
npm.cmd --prefix web run dev -- --host 127.0.0.1 --port 5173 --strictPort
```

前端热更新页面为 `http://127.0.0.1:5173`。两个服务均保持前台运行，不自动打开浏览器；前端命令不会另外启动后端。请始终使用 `127.0.0.1`，避免 `localhost` 的 IPv6 解析与后端 IPv4 监听不一致。

| 服务 | 默认地址 | 用途 |
| --- | --- | --- |
| Go 后端 | `http://127.0.0.1:12048` | 管理 API、公开生成 API、已构建的管理页面 |
| Vite 前端 | `http://127.0.0.1:5173` | 管理页面与 Playground 热更新，代理请求到 Go 后端 |
| HTML 预览 | `http://127.0.0.1:12050` | Playground HTML 预览的独立来源，不是管理页面 |

上述命令只监听本机回环地址，不向局域网或公网暴露。前端代理覆盖 `/api`（含 SSE 与登录 WebSocket）、`/health`、`/v1`、`/v1beta`、`/build/v1`、`/upload` 和 `/media`，保留原始 `Host`（`changeOrigin: false`）以满足管理接口的同源校验；不要为开发关闭这些安全检查。HTML 预览直接连接独立的预览端口，不经 Vite 代理。

#### 配置与数据隔离

首次启动只在不存在时从 `.env.example` 创建 `data/dev/.env`，不会覆盖已有开发配置。通过 `Push-Location` 把开发进程工作目录设为 `data/dev/`，避免读写根目录的 `.env`、`auth/`、`runtime/` 或正式版可执行文件；不要省略此步骤。

| 路径 | 内容 |
| --- | --- |
| `data/dev/.env` | 开发专用代理、API key、管理登录、WAA 等配置 |
| `data/dev/auth/` | 开发账户及认证状态，首次运行为空，需自行导入测试账户 |
| `data/dev/runtime/` | 开发日志、数据库、媒体、管理会话与按需下载的 Camoufox |
| `data/dev/aistudio2api-dev.exe` | 可重复构建的开发二进制 |

这些数据已由 `.gitignore` 中的 `/data/` 排除；不要提交或分享其中的 Cookie、密钥、日志或数据库。上述命令通过进程环境设置 `LISTEN_ADDR`、`PREVIEW_LISTEN_ADDR` 与 `AISTUDIO_AUTH_STATES`，相对账户路径在 `data/dev/` 下解析。其他进程环境变量通常优先于 `data/dev/.env`，但 Web 修改 API key 后写入的 `PROXY_API_KEY_WEB_OVERRIDE=true` 会使保存的密钥优先；测试文件配置前检查该标记及终端是否继承了同名变量。环境变量仅在当前终端及其子进程中生效。

默认 `AUTO_START=false`、`WAA_BACKEND=spidermonkey`，可不导入账户先开发管理界面；启动面板不需要下载 Camoufox。离线测试只使用临时 fixture、mock 与回环地址，不导入真实账户。真实生成、浏览器登录或 Cookie 验证属于单独的联网验收，需要明确授权并使用独立测试账户。

目录隔离不等于同一 Google 账户可同时运行多个 Worker：`%LOCALAPPDATA%/AIStudio2API/runtime-leases/` 中的邮箱租约仍为本机共享，不要删除或绕过锁。与正式服务并行测试时使用不同的测试账户。

#### 重启与参数

修改前端源码后 Vite 自动热更新；修改 Go 源码后，在终端 A 按 `Ctrl+C`，重新执行上述 `go build` 及后续启动命令。前端未变化时可以复用已有内嵌产物；`12048` 上的内嵌页面仍为上次构建的版本，实时前端应访问 `5173`。

依赖锁文件变化后，停止前端和后端，按锁文件运行 `npm.cmd --prefix web ci` 并完整重建。需要验收内嵌前端时，先运行 `npm.cmd --prefix web run build`，再重新编译后端。

| 设置 | 本节示例值 | 说明 |
| --- | --- | --- |
| `LISTEN_ADDR` | `127.0.0.1:12048` | 后端管理/API 地址 |
| `PREVIEW_LISTEN_ADDR` | `127.0.0.1:12050` | 独立 HTML 预览地址，端口不能与后端相同 |
| `AISTUDIO_DEV_API_TARGET` | `http://127.0.0.1:12048` | 前端代理目标，须匹配后端实际地址 |
| Vite `--port` | `5173` | 配合 `--strictPort`，占用时不自动换端口 |

端口被占用或被 Windows 保留时，同时调整终端 A 的监听地址和终端 B 的代理目标。停止时在两个终端分别按 `Ctrl+C`，关闭浏览器标签页不会结束服务。不要按进程名称批量终止其他 Go、Node 或正式服务进程，也不要在开发后端仍运行时重复构建同一个可执行文件。

#### 开发测试

在另一个 PowerShell 终端确认 HTTP 服务和代理可达，无需调用 Google 生成接口：

```powershell
Invoke-RestMethod http://127.0.0.1:12048/health
Invoke-RestMethod http://127.0.0.1:5173/health
```

管理面板已启动不代表生成服务已启动；默认 `STOPPED` 是正常状态。Go 测试需要已生成的 `internal/webui/dist/`，并继承 `CGO_ENABLED=1` 和原生编译、链接路径。以下命令均从项目根目录执行：

```powershell
go test -mod=readonly ./cmd/... ./internal/...
go vet ./...
npm.cmd --prefix web run typecheck
npm.cmd --prefix web run test
npm.cmd --prefix web run lint
npm.cmd --prefix web run format:check
npm.cmd --prefix web run build
```

仅检查相关包时可用 `go test -mod=readonly ./internal/config ./internal/api ./internal/app`；涉及浏览器、真实账户或上游联网的验收需另外在开发实例手动执行，不以 `/health` 成功代替。

| 问题 | 排查方式 |
| --- | --- |
| 找不到 Go、Node 或 npm | 安装上表要求的版本并重新打开终端，用 `go version`、`node --version`、`npm.cmd --version` 确认 PATH |
| 安装或构建失败 | 先处理首个错误；确认 `CGO_ENABLED=1`、C/C++ 编译器以及 SpiderMonkey、libwebp 头文件/库路径，再检查依赖缓存。需要安装依赖时使用 `npm ci`，不修改锁文件 |
| 端口不可用 | 停止已有开发实例或调整端口；用 `netsh interface ipv4 show excludedportrange protocol=tcp` 检查 Windows 保留端口，不必修改系统网络服务 |
| 前端请求 502 / `ECONNREFUSED` | 后端未就绪或 `AISTUDIO_DEV_API_TARGET` 与后端实际地址不一致 |
| 管理请求 401 / 403 | 检查开发配置的管理登录状态；通过同一个 `127.0.0.1` 页面登录，不要把请求改成跨域或启用 `changeOrigin: true` |
| 开发面板没有正式账户 | 开发数据隔离的预期行为，在开发实例自行导入测试账户 |
| 页面看不到最新前端代码 | 热更新访问 `5173`；访问 `12048` 时需重新构建前端并重新编译、启动后端 |

### 账户与普通启动

管理页面“账户”页的“添加账户”菜单提供从 Chrome 导入、粘贴 Cookie、从指纹浏览器导入、浏览器登录和远程添加，也可以重新登录、立即刷新、编辑、启停和删除账户。浏览器登录会在隔离 Camoufox 中完成并自动读取邮箱。启停账户保存后立即返回，停用后等待在途请求结束并关闭 Worker、启用后载入页面同步模型目录，都在后台完成。

浏览器登录与重新登录的显示方式由服务端按请求决定：

- Linux 上 `DISPLAY` 与 `WAYLAND_DISPLAY` 都为空，或管理请求来自非回环地址、带 `Forwarded`、`X-Forwarded-For` 或 `X-Real-IP` 头时，使用管理页面登录窗口
- 其余情况在本机打开可见 Camoufox 窗口

管理页面为每次登录生成随机 ID，在 `POST /api/accounts` 或 `POST /api/accounts/{id}/login` 的 body 中以 `view` 带上该 ID，同时连接 `GET /api/login-view/{ID}` 的 WebSocket，两者在服务端取得同一个登录窗口。使用登录窗口时：

- 隔离 Camoufox 以无头方式启动，Linux 没有 `DISPLAY` 时使用服务启动的 Xvfb，页面保持 Firefox 默认刷新帧率；导航 AI Studio 后立即返回，登录窗口显示载入过程
- 登录窗口连接期间，服务端经 WebDriver BiDi `browsingContext.captureScreenshot` 以 JPEG（质量 0.8）截取最后打开且仍存在的顶层页面，间隔不短于 100 ms，只推送与上一帧不同的画面；每帧先发 JSON 元数据（页面 context、URL、标题、CSS 视口宽高与 devicePixelRatio），再发 JPEG 二进制。弹窗关闭后画面回到原页面
- 管理页面把鼠标移动、按下与抬起、滚轮、按键按下与抬起和粘贴文本经同一连接发回，附带画面所属页面；服务端按到达顺序合并成 `input.performActions`：指针为 mouse，滚轮为 wheel，`KeyboardEvent.key` 的命名键映射为 WebDriver 键码点，粘贴文本逐字符按下与抬起；页面已关闭的输入丢弃，输入内容不写日志
- 会话以 `unhandledPromptBehavior` 让 alert、confirm 与 prompt 保持打开，`browsingContext.userPromptOpened` 时登录窗口显示对话框，用户的选择以 `browsingContext.handleUserPrompt` 不经命令锁发送，打开对话框的输入命令随之返回
- 隐藏登录窗口或断开 WebSocket 不取消已接收的账户任务，可以用同一 `view` 重新连接；显式 `DELETE /api/accounts/tasks/{id}` 取消任务，等待 Camoufox、profile 与隔离登录目录等执行资源释放后返回 204 并移除任务

登录期间登录用的 Camoufox 退出时，登录以以下错误结束：

- 浏览器以退出码 0 正常退出（关闭了 Camoufox 登录窗口）：`登录窗口已关闭，登录没有完成`
- 浏览器以其他退出码退出：`登录浏览器意外退出: Camoufox 已退出，退出码 <退出码>`，并附 Camoufox 最近的输出；退出码的含义见 [Camoufox 后端](#camoufox-后端)

Google 要求验证账户时，登录窗口与验证账户的窗口停在验证页，页面回到 AI Studio 时或距上次核对满 10 秒时发一次生成请求核对验证状态：

- 一次核对最长 3 分钟，到期时任务卡显示“核对没成功”，点开是停在哪一步（等账户的在途请求结束、账户页面没有载入完成、核对用的生成请求没有返回）与下一步操作
- 一次核对到期后，同一窗口停止自动核对；关闭窗口后再核对一次

`setup` 提供以下五种命令行导入入口：

| 入口 | 命令 | 适用场景 |
| --- | --- | --- |
| 扫描本机 Chrome | `aistudio2api setup` | 交互选择可导入 Profile |
| 指定 Chrome 账户 | `aistudio2api setup --profile <PROFILE>` 或重复使用 `--email` | 批量、确定性导入 |
| 隔离登录 | `aistudio2api setup --login` | 可见 Camoufox 中手动完成 Google 登录，需要图形界面，没有图形界面时报错并指向管理页面的浏览器登录 |
| 文件导入 | `aistudio2api setup --storage-state <file>` | 导入 Playwright storage state 结构 |
| Cookie 导入 | `aistudio2api setup --cookie-file <file>`、`--cookie <Cookie 请求头>` 或 `--cdp <调试地址>`，账户邮箱按 Cookie 识别 | 导入浏览器扩展导出的 Cookie JSON、Netscape cookies.txt、一行 Cookie 请求头，或经远程调试地址读取指纹浏览器与 Chromium 中的 Cookie |

`setup` 还接受以下参数：

| 参数 | 作用 |
| --- | --- |
| `--chrome-root <DIR>` | 指定 Chrome User Data 根目录 |
| `--proxy <URL>` | 固定到账户初始化、WAA 与业务请求 |
| `--locale <LOCALE>` | 设置账户语言，省略时按出口位置 |
| `--timezone <IANA_ZONE>` | 设置账户时区，省略时按出口位置 |
| `--remote <origin>` | 账户上传到该远程实例，放在子目录下时带上子目录，非本机地址必须使用 HTTPS |
| `--token <TOKEN>` | 远程实例的配对令牌，省略时从标准输入读取 |
| `--renew` | 在前台为本机上传到 `--remote` 实例的 Chrome 导入账户按时续签，用于重启电脑后恢复续签；不带 `--token` 与导入参数 |

`setup` 的导入模式：

- 文件导入：`--storage-state`
- Cookie 导入：`--cookie`、`--cookie-file` 或 `--cdp`，账户邮箱按 Cookie 验证，`--authuser N` 选择官网 `/u/N/` 会话。支持请求头、多行文本、扩展/storage-state JSON 和 Netscape 文件，UTF-8 上限 1 MiB；只保留 google.com 及其子域 Cookie 并检查签名所需凭据。优先使用受保护的文件，避免 Cookie 写入命令行历史
- `--cdp` 接受 `host:port`、HTTP 调试地址或浏览器级 `ws://` 地址：
  - Chromium 经 CDP `Storage.getCookies` 读取全部未分区 Cookie，再附加到第一个页面读取 `navigator.language` 与 Intl 时区，未给 `--locale`、`--timezone` 时作为账户的语言与时区
  - Firefox 内核浏览器（`/json/version` 无 CDP 信息、产品名为 Firefox，或 `ws://` 根路径与 `/session`）经 WebDriver BiDi `session.new` 与 `storage.getCookies` 按默认用户上下文和 `https://aistudio.google.com` 的 `storageKey` 分区读取
  - 同键保留先出现的未分区项，排除第三方站点与其余容器的 Cookie
- 管理页面支持粘贴或读文件，并可选择验证方式。`POST /api/accounts/import/cookies` 接受 `{items:[{email?,cookies?,cdp?,auth_user,method?}],proxy?,locale?,timezone?}`，每批最多 100 项、整个 JSON 上限 8 MiB，每项 Cookie UTF-8 上限 1 MiB、最多 1000 条。`method` 在每项内，省略为 `browser`，在无头 Camoufox 中验证真实邮箱并保存轮换 Cookie 与指纹；显式 `http` 直接请求 AI Studio 页面识别真实邮箱并验证 `ListModels`，受 `INIT_TIMEOUT` 限制，不启动浏览器或执行 WAA。失败不隐式降级。上传的 `email`、身份、origins 与 OAuth 扩展不可信，只在真实验证成功后发布账户，已有账户不覆盖
- HTTP 导入任务成功只代表认证状态已提交，不同步新的 PageCatalog；后续显式启动服务或刷新时，才按所选后端及 Worker 预算获取目录。不能把 202、HTTP 认证通过或账户 `ready` 当成目录、WAA、生成或 Drive 授权全部就绪
- 登录、Chrome/Cookie 导入与账户编辑使用 `AccountEnvironmentFields` 的普通输入框，手工填写 locale/IANA 时区；新账户不预填地区，Cookie 对话框在“更多设置”中填写，当前未接入候选选择组件。服务端按显式输入、CDP 浏览器地区、出口 IP 地理位置的顺序补齐新账户的地区。`PUT /api/accounts/{id}` 的 `locale`、`timezone` 写入配置且运行时继续复用
- 管理页面的创建、重新登录、Chrome 与 Cookie 导入统一返回 `202 {task}`，不再提供旧 201 同步单对象。任务用独立于 HTTP 请求、但绑定管理生命周期的 context 顺序处理账户，`GET /api/accounts/tasks` 和 SSE `account_tasks` 给出当前列表；`items[].code` 记录解析、验证与重复失败。明显非法的 `method`、`auth_user`（须为 0 到 9）及旧顶层 `method` 在 202 前返回 400
- 显式 DELETE 取消并等待执行释放后返回 204、移除记录；停服取消但未 DELETE 的任务保留 `state=failed`，未完成项为 `state=failed,code=account_task_canceled`。排队项为 `pending`，执行项为 `running`，正常终态为 `done` 或 `failed`。账户任务仅在内存登记，不写入 `states.db`，重启不恢复；客户端断开不能代替 DELETE
- 浏览器登录任务带登录窗口 ID，页内登录窗口隐藏或页面刷新后以同一 ID 重新连接；管理页面通过共享任务状态与 SSE 更新各项结果
- “从指纹浏览器导入”从本机进程命令行找出带 `--remote-debugging-port` 的浏览器（端口为 0 时读取 Chromium 用户数据目录的 `DevToolsActivePort` 或外部 Firefox profile 目录的 `WebDriverBiDiServer.json`，不给端口值时按 Firefox 默认端口 9222），逐个读取 Cookie 并识别账户，列出可导入、已导入与未登录的浏览器
- 隔离登录：`--login`
- 浏览器导入：Chrome 导入参数

Chrome 导入先验证真实邮箱，再对同邮箱账户原地更新认证材料，保留已有账户配置、指纹和资源归属；原始 Cookie/CDP 导入仍拒绝覆盖已有账户。受限账户在发现列表中显示原因，不参与默认选择、全选或提交。

`setup` 写入本机时要求 `AISTUDIO_AUTH_STATES` 指向一个账户目录。

加 `--remote` 时，Chrome 导入、隔离登录、文件导入与 Cookie 导入照常在本机完成，结果凭远程实例账户页“远程添加”生成的配对令牌逐个上传，隔离登录同时上传 Camoufox 指纹。远程账户使用远程实例的默认代理，`--proxy` 只用于本机导入与登录。来源带可续签 Chrome OAuth 材料时，上传完成后命令留在原电脑前台：立即并在每次会话签发 100 分钟后以本机 Chrome 来源与 OAuth 材料签发新会话，经 `PUT /api/pairing/accounts/{account}/cookies` 凭上传响应的 `renewal_token` 更新远程 Cookie，失败时 5 分钟后重试，沿用尚未送达且签发不到 100 分钟的会话；远程返回 401 `pairing_renewal_invalid` 或 404 `account_not_found` 时停止该账户并从记录中删除，其他失败照常重试，每次一行日志。OAuth 与 token 保存在原电脑的 `runtime/remote-renewals.json`（权限 0600），`--remote <origin> --renew` 读取该 origin 的记录恢复续签。服务端不信任上传邮箱、OAuth 或 localStorage，按安全 Cookie 解析和真实 HTTP 验证后提交，只在 `pairing-renewal.json` 保存 token 摘要；不能在服务器独立使用原电脑的设备材料续签。没有可续签 Chrome 来源的导入完成后退出。

`setup` 的代理与账户环境：

- `--proxy` 会同时固定到新账户的初始化、WAA 与业务请求，接受 HTTP、HTTPS 或 SOCKS5 URL，代理认证写在 URL 的 `user:password@` 部分；未指定时导入与登录使用 `PROXY` 中的第一个代理，新账户不设账户代理
- `--locale` 和 `--timezone` 设置账户环境；未指定的项按 setup 出口（`--proxy`，未指定时为 `PROXY` 中的第一个代理或直连）的地理位置填写，命令输出出口 IP、国家与采用的语言和时区；`--remote` 上传的账户由远程实例按它的出口填写
- `--timezone` 不是有效的 IANA 时区名时命令报错退出；`account.json` 中的时区无效或为 `Local` 时，服务记录告警并按 `UTC` 运行，不改写文件

Camoufox 按以下顺序定位：

1. `CAMOUFOX_PATH`（`.env` 或进程环境变量），可填可执行文件本体或安装目录（macOS 支持 `.app` 目录）
   - 以 `camoufox` 或 `camoucat` 命名的发行包都能识别
   - 同时填了 `CAMOUFOX_VERSION` 时以路径为准
   - 路径不存在或读不出 `application.ini` 版本时报错
   - 版本与内置版本不同时照常使用，服务日志与管理端提示版本不一致与缺失的自建改动
2. `CAMOUFOX_VERSION`（`.env` 或进程环境变量），定位 `runtime/camoufox-versions/<版本>/`（及可执行文件旁的同名目录）中同版本构建，缺失时经服务代理从 `Mag1cFall/camoufox` Releases 下载；内置版本用代码内置校验值，其他版本用 Release 自带的校验文件，没有校验文件时记录提示并照常使用；标签不存在或该平台没有安装包时报错并列出可用标签
3. 未指定上述两项时，定位 `runtime/camoufox/` 及可执行文件旁的同名目录，只使用 `application.ini` 中 `Version` 与程序内置版本相同的构建，版本不符的候选被跳过

两项留空且本地没有内置版本时自动下载当前平台的内置版本：

- 连接中断、停滞（连续 30 秒没有收到数据）或服务端返回 5xx 时，依次等 1、2、4、8 秒后从断点续传，共尝试 5 次
- 下载完成后校验 SHA-256，流式解压期间并行将 `omni.ja` 与 `browser/omni.ja` 重压为 DEFLATE
- 下载失败时，错误给出发行包地址与 `runtime/camoufox/` 的绝对路径（Linux 与 macOS 同时给出 Windows 字体分包地址与 `runtime/camoufox-win-fonts/fonts-win-v1/` 的绝对路径）；手动下载并解压到对应目录后，之后的启动直接使用它
- Linux 与 macOS 经 `CAMOUFOX_PATH` 或 `runtime/camoufox/` 定位到已有浏览器时，如字体目录缺少 Windows 字体分组或 `TwemojiMozilla.ttf`，自动复用或下载 `runtime/camoufox-win-fonts/fonts-win-v1/` 硬链接补齐，已齐时只做存在性检查

各平台发行包的字体：

- Windows 发行包的 `fonts` 目录只带 Firefox 自带的 Twemoji，页面使用系统字体
- Linux 与 macOS 首次安装时另下载独立的 Windows 指纹字体分包到 `runtime/camoufox-win-fonts/` 并跨版本复用，安装 Camoufox 时硬链接到 `runtime/camoufox/`（Linux 保留分组目录与 `groups.json` 供生成 fontconfig，macOS 扁平放入 `Contents/Resources/fonts/`）

Camoufox 启动失败时的错误：

- Camoufox 在报告 WebDriver BiDi 端点前退出时，错误为 `Camoufox 在报告 BiDi 端点前退出，退出码 <退出码>，最近的输出：` 加 Camoufox 最后 20 行输出，没有输出时只写退出码；退出码的格式与运行中退出相同（见下文）
- 输出含 `cannot open shared object file` 时，错误只写明退出码与 `ldd` 查到的 Camoufox 及其依赖库缺少的全部系统库；Debian 系发行版另附安装这些库与 Xvfb 的 `apt-get satisfy` 命令
- 没有 `DISPLAY` 且找不到 Xvfb 时，错误同样附上该命令

日常启动只需运行二进制或 Go 入口，再从管理页面启动生成服务：

```powershell
./aistudio2api.exe
go run ./cmd/aistudio2api --listen 127.0.0.1:2048 --open-ui
```

日常服务入口接受以下参数：

| 参数 | 作用 | 默认来源 |
| --- | --- | --- |
| `--auth <PATHS>` | 覆盖本次进程使用的账户文件、目录或逗号分隔路径 | `AISTUDIO_AUTH_STATES` |
| `--listen <HOST:PORT>` | 覆盖管理页面与 API 的监听地址 | `LISTEN_ADDR` |
| `--proxy <URL>` | 覆盖每次新建生成服务实例使用的全局代理 | `PROXY` |
| `--open-ui` | 启动后打开管理页面 | 无参数启动时为 `true` |

管理页面与 `/api` 控制面在生成服务停止时继续运行。停止生成服务会取消活动生成请求、当前账户任务并关闭 WAA Worker；再次启动会重新读取账户模型目录。生成服务启动期间到达的公开 API 请求等启动结束再处理，启动失败时与停止时一样返回 503 `service_stopped`，错误信息说明在管理页面启动服务或开启自动启动。命令行版关闭启动窗口或按 `Ctrl+C` 才会退出整个管理进程；桌面版从托盘退出，Linux 无托盘宿主时关闭窗口退出。

## 2. 目录、组件和运行依赖

```text
cmd/aistudio2api/        薄入口，只调用 internal/app 的 app.Run
internal/app/            配置、账户装配、认证续签、信号、生成服务实例、调度和服务生命周期
internal/bindelta/       在线更新差分补丁的还原，更新程序与 build/delta 共用
internal/setup/          Chrome 导入、storage-state 导入、Cookie 导入与隔离登录命令
internal/aistudio/       账户、MakerSuite、WAA、模型、工具、上传、媒体和规范事件
internal/api/            OpenAI、Responses、Anthropic、Gemini 与管理端 HTTP 路由
internal/camoufoxnative/ 原生 WebDriver BiDi、WAA 页面与隔离登录
internal/waa/            SpiderMonkey WAA：BotGuard VM、Firefox 形状宿主与 SpiderMonkey cgo 绑定
internal/imagecodec/     生成图片的 JPEG 解码、CatmullRom 缩放、PNG 编码与经 cgo 链接 libwebp 的 WebP 编码
internal/resample/       语音 PCM 的 Kaiser 窗 sinc 多相重采样
internal/proxydial/      上游代理拨号与带认证代理的本机 SOCKS5 中转
internal/egress/         经出口在线查询公网 IP、国家与时区，推出出口所在地的语言
internal/requestdb/      请求用量账本与可选正文的 SQLite 存储
internal/statedb/        Responses 与 Interactions 续接节点的 SQLite 存储
internal/promptdb/       Playground 对话的 SQLite 存储
internal/sqlitedb/       SQLite 打开、按建表语句同步表结构与空闲页回收
internal/pricing/        用量估算费用使用的 Gemini API 单价表
internal/chromeauth/     Windows Chrome OAuth/DBSC 发现、导入和续签
internal/config/         全局配置的读取、校验和原子写回
internal/i18n/           服务文案的翻译表、系统语言识别与控制台输出翻译
internal/webui/          嵌入并提供 Vue 构建产物
internal/desktop/        桌面版窗口、系统托盘、启动画面与 Wails 更新器接入
web/                     Vue 3、TypeScript、Vite+ 和 Tailwind CSS 源码
docs/                    开发流程与私有协议说明
build/                   应用图标、Windows 资源、macOS Info.plist 与 Linux 打包配置
auth/                    每账户配置、认证状态和可恢复运行状态
auth/.leases/            跨进程账户请求锁与 runtime-state.json 事务锁，账户目录删除后启动清理时删除
auth/.waa-interpreters/  SpiderMonkey 后端按 hash 缓存的 WAA 解释器，启动清理时只保留最新 4 个与 24 小时内写入的
auth/.camoufox-startup-cache/ 按 Camoufox 版本与语言共享的 profile 启动缓存，写入新版本时删除其他版本的
runtime/camoufox/           Release 使用的 Camoufox 运行时
runtime/camoufox-win-fonts/ Linux 与 macOS 跨版本复用的 Windows 指纹字体分包
runtime/requests.db      请求用量账本与可选正文
runtime/states.db        Responses、Interactions 与 Chat 音频回复的续接节点
runtime/prompts.db       Playground 对话
runtime/media/           MEDIA_OUTPUT=url 时按内容命名保存的生成媒体，总量超过 1 GiB 时删除最久未使用的文件
runtime/prompt-media/    Playground 对话的附件媒体，不再被对话引用的由回收任务删除
runtime/logs/            LOG_FILE=true 时的服务日志，按 LOG_MAX_TOTAL_MB 删除最旧的文件
runtime/admin-sessions.json 管理端“30 天内保持登录”的会话
```

主依赖方向：

```text
cmd/aistudio2api
  -> internal/app
       -> internal/api
       -> internal/aistudio
       -> internal/setup
       -> internal/camoufoxnative
       -> internal/config
       -> internal/webui

internal/setup
  -> internal/aistudio
  -> internal/camoufoxnative
  -> internal/chromeauth
  -> internal/config
```

请求链保持单向：

```text
HTTP route
  -> client protocol decoder
  -> canonical request
  -> capability-aware account lease
  -> AI Studio array encoder
  -> per-account WAA proof
  -> GenerateContent transport
       spidermonkey (default): Go HTTP via account egress, Firefox headers and account Cookie
       camoufox: XMLHttpRequest sent by the fingerprinted page, response pushed via WebDriver BiDi
  -> incremental response decoder
  -> canonical events
  -> client protocol response
```

WebSocket 入口沿用相同分层：`internal/api` 解码公开协议，`internal/app` 绑定账户和运行状态，`internal/aistudio` 执行 WebChannel 与规范事件转换。公开适配器只消费规范请求与事件；账户文件、WAA 对象、原始数组和资源粘性由 `internal/aistudio` 与 `internal/app` 管理。

一次请求中的决策点与负责代码（按请求流转顺序）：

| 决策 | 负责文件与函数 |
| --- | --- |
| 入口鉴权与账户范围 | `internal/api/middleware.go` `authMiddleware` / `accountContextMiddleware` |
| 模型映射、后缀与通道路由 | `internal/app/runtime.go` `trackedService.mappedModel`、`internal/aistudio/channel.go` `AccountPool.selectionChannelsLocked` |
| 模型能力判断 | `internal/aistudio/service.go` `AccountLease.Model`、`internal/aistudio/generate.go` `validateGenerateEntry` |
| 对话中途的系统消息 | `internal/api/generate.go` `appendWithReminders`、`internal/aistudio/turns.go` `normalizeTurns` |
| 续写 | `internal/aistudio/turns.go` `normalizeTurns`、`internal/aistudio/generate.go` `Client.decodePlaygroundRounds` |
| 自动压缩 | `internal/api/responses_compaction.go` `server.generateCompactionSummary`、`internal/api/anthropic_context.go` `server.applyAnthropicContextEdits` |
| 工具约束与 MCP 白名单 | `internal/aistudio/tool_contract.go` `prepareToolRequest`、`internal/api/openai.go` `restrictMCPServer` |
| 独立用户文本改写与思考引导 | `internal/aistudio/chinese_rewrite.go` `applyChineseRewrite`、`internal/aistudio/thinking_guard.go` `applyThinkingGuard`；默认 `off` / `false` |
| 历史回复与状态续接 | `internal/aistudio/model_turns.go` `modelTurnHistory.restore`、`internal/api/responses.go` `server.prepareResponses` |
| 附件与媒体处理 | `internal/aistudio/upload.go` `PooledService.UploadInlineMediaToLease`、`internal/api/remote_media.go` `inlineRemoteMedia` |
| 选账户与 Worker 调度 | `internal/app/runtime.go` `trackedService.acquireWarmLease`、`internal/aistudio/accounts.go` `AccountPool.TryAcquireFor` |
| 备用请求与超时控制 | `internal/app/hedge.go` `trackedService.awaitFirstEvent`、`internal/app/runtime.go` `trackedService.startAttempt` |
| 换号与换号计数 | `internal/app/runtime.go` `trackedService.generateWithRetry` / `countSwitchFailure` |
| 冷却判定与冷却放行 | `internal/aistudio/quota.go` `QuotaCooldownForError`、`internal/aistudio/accounts.go` `selectionCooldown` |
| 认证续签与 DBSC 刷新 | `internal/app/auth_retry.go` `authRuntimeRefresher.do` / `ensureBoundAccount` |
| WAA 证明 | `internal/aistudio/service.go` `WorkerProtectedTransport.DoProtected`、`internal/aistudio/runtime_native.go` `NativeWorker.Prepare` |
| 上游出口与连接隔离 | `internal/aistudio/transport_http.go` `MakerSuiteHTTPTransport.clientForAccount`、`internal/aistudio/transport_browser.go` `browserRoundTripper.RoundTrip` |
| 内容拦截与错误映射 | `internal/aistudio/generate.go` `Client.Generate`、`internal/api/errors.go` `statusFromError` |

### Camoufox 后端

Camoufox 由 Go 通过 WebDriver BiDi 直接管理。启动数据面时，服务按 `WARM_WORKER_LIMIT` 逐个准备隔离、无头、长驻的账户 runtime，并在需要其他账户能力时替换最久未用的空闲 runtime。

无头 runtime 的刷新帧率与绘制：

- 软件 vsync 为每秒 60 次；浏览器启动与首次载入官网页面期间，页面每秒刷新 60 帧
- Worker 就绪后，`gfx.display.frame-rate-divisor` 设为 60，每 60 次 vsync 分发一次，页面每秒刷新 1 帧；同时服务经 WebDriver BiDi 访问浏览器界面层（Camoufox 以 `MOZ_REMOTE_ALLOW_SYSTEM_ACCESS=1` 启动），把标签页的 `renderLayers` 设为 false，标签页停止光栅化与合成，页面的可见状态、焦点、动画帧与定时器照常
- 界面运行的输入、点击与新开对话期间，分频设为 1、`renderLayers` 设为 true，页面从下一次 vsync 起每秒刷新 60 帧；全部界面操作结束后恢复每秒 1 帧并停止绘制
- WebRender 以单通道灰度光栅化字形；Windows 上定时器线程在最早的定时器到期时唤醒
- Worker 就绪 2 秒后与最后一次界面操作 5 分钟后，服务发出 `memory-pressure`，各进程回收 GC 堆与渲染缓存

各主机按账户指纹呈现 Windows 版 Firefox：

- WebGL 在所有主机上强制启用，取账户指纹中的 Windows 显卡配置；语音列表在所有主机上只含账户指纹中的语音
- 非 Windows 主机上，Camoufox 按 Windows 版 Firefox 的字体偏好解析字体名，字体白名单补入已声明字体所在字体文件的其他字体族名
- 非 Windows 主机上启用 WebGPU、Windows 10 滚动条样式与 2 声道 48 kHz 的 AudioContext，`prefers-reduced-motion` 为 `no-preference`，站点存储的全局上限固定为 50 GiB；指纹没有 `window.innerHeight` 时取 `window.outerHeight` 减 Windows 浏览器界面高度 85
- 非 Windows 主机无头运行时，服务经 WebDriver BiDi 移动主窗口，使页面内容区的屏幕坐标与 Windows 版一致
- Linux 上 Camoufox 只加载发行包内的 Windows 字体（字形微调为 `hintslight`），按 Windows 字体替换表解析字体名
- macOS 上服务在启动 Camoufox 前把 Windows 字体替换名写入发行包字体的 name 表，并给这些字体的 PostScript 名加 `-Windows` 后缀，与系统同名字体区分；快捷键修饰键为 Control
- 没有 `DISPLAY` 的 Linux 主机上，每个无头 Camoufox 使用服务启动的 Xvfb 虚拟显示，WebGL 经 Mesa GLX 软件渲染，Camoufox 退出时一并结束该 Xvfb

profile、缓存与进程：

- 每个 runtime 使用关闭时删除的临时 profile；创建临时 profile 的进程在 profile 内持有锁文件，运行时装配时删除锁已释放的遗留 profile
- HTTP 磁盘缓存写入账户目录的 `camoufox-cache/`，同一账户重启时复用官网静态资源；同一账户同时存在的第二个 runtime 使用临时 profile 内的缓存；账户缓存由后台关闭中的旧 Worker 占用时，新 runtime 在载入页面前等它释放
- Firefox 启动缓存（`startupCache` 与 `compatibility.ini`）按 Camoufox 的版本、BuildID 与界面语言保存在 `auth/.camoufox-startup-cache/<版本>-<BuildID>-<语言>/`：
  - 新 profile 从中硬链接（跨卷时复制），浏览器干净退出后写回
  - Camoufox 换了安装目录时，由下一次干净退出的浏览器重新写入；Camoufox 升级后删除旧版本的目录
  - 缺少 `startupCache.8.little` 时启动前放入占位文件，Firefox 改在退出时写缓存，磁盘忙时启动不等待写盘
- Windows 上服务启动时在后台删除精确指向本产品 Camoufox（通过版本校验的 `CAMOUFOX_PATH` 与 `runtime/camoufox/` 中已安装的各版本）的跳转列表与通知中心注册项以及目标为其中 `private_browsing.exe` 的开始菜单快捷方式；解析不到本产品的 Camoufox 时不清理
- Windows 上每个 Camoufox 进程树加入服务进程持有的 Job，服务进程退出时由系统一并结束
- Camoufox 启动后 30 秒没有回应 WebDriver BiDi 连接或 `session.new` 时，服务结束该进程并重新启动，直到本次 Worker 启动超时

每个 runtime 以临时对话打开官网新对话页 `/prompts/new_chat?model=<模型>&temporary=true`：

- 页面脚本之前注入的预载脚本取得官网应用的 WAA service 对象
- 页面发出的 MakerSuite 请求提供动态请求头，`GetLoggingContext` 响应提供 `X-Goog-Ext-519733851-Bin`

最后一轮是带文本的 user 轮次，或是回应页面最后一轮函数调用的函数结果时，GenerateContent 在页面界面运行：

- 服务先关闭页面上出现的已知弹层：欢迎对话框、引导浏览浮层与 Cookie 提示条
- 文本轮次：输入框没有焦点时，服务先以可信指针点击输入框（官网新开对话后焦点已在输入框中）；再把该轮各文本 Part 以空格连接的文本开头写入剪贴板，以可信键盘按 Ctrl+V 粘贴到输入框，最后以可信指针点击 Run。写入的开头最多 25000 个 UTF-16 码元，与官网把更长的粘贴转为文本附件的长度相同
- 文本含官网粘贴时转为附件的 Google 文档、云端硬盘、YouTube 或 Figma 链接时按 Ctrl+Shift+V，官网按住 Shift 的粘贴保留原文
- 函数结果：在最后一轮是该函数调用的标签页上，服务把函数结果粘贴到函数调用块中并提交
- 页面应用生成 proof 并创建 GenerateContent 的 `XMLHttpRequest`，发送时正文换成 Go 编码的业务正文与这份 proof；响应头与响应块由页面经 WebDriver BiDi `script.message` 通道推送给 Go
- 服务从页面发出这个请求起等待响应，页面仍在处理 Run 点击时也是如此
- 随后的 CountTokens 与统计上报由页面应用发出
- 请求取消时点击 Stop；取消在两次界面操作之间生效

一轮结束后标签页上的对话：

- 一轮返回 200、响应正文读完且回答不是函数调用时，服务在后台点击 New chat 并丢弃该对话（临时对话中新开的对话仍是临时对话），下一轮在空白对话中直接输入
  - 新开对话期间到达的请求等待该标签页
  - 同一账户另有空白标签页或有请求正在操作界面时，先让请求操作界面，新开对话最多推迟 3 秒
- 回答是函数调用时，标签页留在当前对话等待函数结果
- 上游返回 200 以外的状态时，下一轮在当前对话中直接输入
- 其余情况下标签页保留该对话：下一轮与上一轮的对话相同时点击该轮的 Rerun，在其后追加 model 与 user 两轮时在当前对话中继续，其余对话先点击 New chat 并丢弃当前对话
- 同一账户同时进行的界面请求各用一个标签页；全部标签页都在运行对话时，服务在后台新建标签页并载入官网页面，同时等已有标签页空出，先到哪个用哪个

其余受保护请求的正文由 Go 编码，proof 由 WAA service 生成，通过同一固定指纹页面以官网同样的 `XMLHttpRequest` 发送，响应同样经 `script.message` 推送给 Go。其中 GenerateContent 带官网点击 Run 时的 `Priority: u=0`，页面在一次可信 Pause 按键的处理中发出它。

WebDriver BiDi 命令在同一连接上并发执行：

- 每条命令带唯一 ID，后台读取连接的 goroutine 按 ID 把响应交给等待的调用方
- 单条命令最长 150 秒
- 请求取消或超时时调用立即返回，迟到的响应被丢弃，其他命令照常执行

Camoufox 运行中与服务的 WebDriver BiDi 连接断开时，服务最多等 5 秒看浏览器进程是否退出，等待中的命令与请求、连接断开后新发的命令都以同一个错误结束：

- 进程已退出：错误为 `Camoufox 已退出，退出码 <退出码>，最近的输出：` 加 Camoufox 最近 20 行输出，没有输出时只写退出码；网页脚本的控制台消息（`JavaScript warning: https://…` 这类行）不计入
- 进程仍在运行：错误为 `BiDi 连接已断开: <原因>`
- Windows 上退出码以十六进制显示，如 `0xC0000409` 为浏览器崩溃；浏览器进程被其他程序强制结束时退出码由该程序决定，`taskkill /F` 为 `0x00000001`，PowerShell `Stop-Process` 为 `0xFFFFFFFF`；其他系统为十进制退出码，进程被信号结束时为信号名

其他 MakerSuite、Drive 与媒体控制面请求使用账户固定出口的 Go HTTP transport。

#### 有头模式：页面显示与实际请求的对应

开启 `CAMOUFOX_HEADED=true`（`WAA_BACKEND=camoufox` 且本机存在图形界面时生效）后，浏览器以可见窗口运行，可与 `CAMOUFOX_BROWSER_MODE=isolated` 或 `shared` 任意组合。页面生成 WAA proof 并发出 `XMLHttpRequest`，发送时正文替换为 Go 编码的实际请求。

| 项目 | 页面显示 | 实际请求 |
| --- | --- | --- |
| 模型 | 默认模型，请求后空闲 5 秒异步切换 | Go 编码客户端请求的模型 ID |
| 运行设置 | 保持默认控件值 | Go 编码采样、思考、安全、上限与格式参数 |
| 系统指令 | System Instructions 栏为空 | Go 编码系统指令与中途提醒 |
| 历史与提示词 | 仅最后一轮用户文本开头，完成后点 New chat 清空 | Go 编码完整多轮上下文与完整文本 |
| 附件 | 无文件卡片，纯附件时输入框显示 `.` | Go 编码内联数据或 Drive 引用 |
| 工具与函数调用 | 右侧开关默认；函数调用保留对话并提交结果块 | Go 编码工具声明与开关；结果块原生提交 |
| 续写轮 | 原生与自动续写无界面变化；改写续写显示续写片段 | 原生与自动续写走页面后台请求；改写续写经 Run 发送 |
| 截断与网址 | 达到输出上限时正常结束；新开对话后网址去掉 `temporary=true` | 浏览器桥按真实结束块收尾页面续写，对话保持临时状态 |
| 页面已吐字但客户端未收到 | 页面先出现思考或正文 | 服务实时转发，差异来自思考配置或非流式 |
| 窗口标题 | 账户与当前状态，标签栏右侧同步显示 | 不进入页面与请求 |
| 换号、并发与窗口尺寸 | 按账户分窗铺满显示；同账户多路开多标签页 | 每账户独立容器、Cookie、存储、指纹与代理 |
| 最小化或关闭窗口 | 最小化后页面照常运行；关闭后窗口消失 | 最小化不影响请求；关闭后该账户的下一次请求重新打开窗口，浏览器 3 秒内没有退完时由服务结束它；共用浏览器时其他账户的窗口与请求照常 |
| 窗口没有回应 | 画面停住 | 每账户一个浏览器时，新请求等 10 秒仍没有回应就结束这个浏览器并重建；共用浏览器时继续等待 |
| 非界面请求 | 聊天区无变化 | 后台 `XMLHttpRequest` 或 Go HTTP 发出 |
| 两个 WAA 后端 | SpiderMonkey 无窗口；Camoufox 无界面时回退无头 | 仅 Camoufox 启动浏览器进程 |

说明：

- **模型、运行设置、系统指令与工具开关**：所有请求参数由 Go 编码写入 `GenerateContent` 正文；页面模型卡片在请求结束后的空闲窗口内异步切换，面板中缺少该模型或请求连续到达时保持当前卡片。
- **历史、提示词与附件**：输入框仅粘贴最后一轮用户文本开头（上限 25000 个 UTF-16 码元，含 Google 文档、云端硬盘、YouTube 或 Figma 链接时按 Ctrl+Shift+V 保留纯文本），纯附件轮次写入 `.` 以启用 Run 按钮；返回 200 且非函数调用结束后，后台点击 New chat 回到空白临时对话供下一轮复用。
- **续写轮、截断与网址**：支持原生续写的模型收到以 assistant 轮结尾的请求，以及长输出触发的多轮自动续写，均经页面后台 `XMLHttpRequest` 直接发出；改写续写（`CONTINUATION_REWRITE`）按文本轮次粘贴续写提示词片段触发 Run。上游达到输出上限返回 `MAX_TOKENS` 与续写游标时，页面自行发出的续写请求由浏览器网络桥按上一轮真实结束块结构返回正常结束响应（HTTP 200），页面保持正常完成状态。后台点击 New chat 后网址由 `new_chat?temporary=true` 变为 `new_chat`，页面保持临时对话状态（可见临时对话标识）。
- **页面已吐字但客户端尚未收到**：服务收到上游流式分块后立即转发；当客户端关闭思考输出（`includeThoughts: false`）、忽略 `reasoning_content` 或发起非流式请求时，页面会先渲染思考摘要或流式正文，客户端则等到正式正文首块或整轮结束后才显示。
- **窗口标题**：显示账户邮箱与状态：载入 AI Studio、空闲、正在生成的模型、同时处理的请求数，或上一次请求失败的 HTTP 状态；`shared` 下地址栏右侧的容器名也是账户邮箱。登录与验证窗口显示 Google 页面自己的标题。
- **换号、多路并发与窗口尺寸**：`isolated` 下每账户独立进程与窗口，`shared` 下共用单浏览器进程、每账户独立顶层窗口；窗口按账户指纹的外框尺寸打开，页面铺满窗口内容区；同一账户并发多个界面请求时在同一窗口内增开标签页，空闲后回收多余标签页。
- **非界面请求与后端差异**：`CountTokens` 与无界面文本轮次的受保护生成由页面在后台借可信 Pause 键触发 `XMLHttpRequest` 发出，模型目录、文件上传等控制面请求经 Go HTTP 发出。`WAA_BACKEND=spidermonkey` 在服务进程内执行 WAA 与 Go HTTP 请求，只有 `WAA_BACKEND=camoufox` 启动浏览器窗口。

### SpiderMonkey 后端

`WAA_BACKEND=spidermonkey` 时 WAA 全部在服务进程内完成，生成服务不需要 Camoufox；账户页的浏览器登录在首次使用时准备 Camoufox。每个账户 runtime 依次：

1. 在服务进程内请求官网页面、页面 HTML 引用的样式表与脚本、网站图标与 Cloud Console 认证预热 iframe
2. 请求 `GetLoggingContext` 得到公开请求头
3. 调用 `Waa/Create` 取得 challenge，按 hash 下载解释器并缓存到 `auth/.waa-interpreters/`
4. 在 `internal/waa` 链接的 SpiderMonkey 与 Firefox 形状宿主中执行 program；program 插入的 iframe 由宿主以 Firefox iframe 导航请求

运行中：

- 页面子资源与解释器按 Firefox HTTP 缓存的新鲜度与条件请求规则发送，缓存元数据写入账户目录的 `spidermonkey-cache.json`
- 带页面提示词的 GenerateContent 先在宿主页面的输入框填入提示词并点击 Run，再生成 proof
- 受保护请求携带 Firefox 请求头与账户 Cookie，由账户固定出口的 Go HTTP transport 发送
- 收到响应头后，在后台把页面当前的 Cookie 写回账户；回答的结束不等写回，关闭 Worker 前等写回完成，最多 3 秒

默认 `WAA_BACKEND=spidermonkey`、`WARM_WORKER_LIMIT=0`，不创建常驻热池；显式启动或刷新所需的目录页面仍占用统一活动与启动预算。两个后端都固定以 `temporary=true` 打开页面，移除 `TEMPORARY_CHAT` 与额外 Hello 预热生成。可选 Camoufox 的 BiDi 并发命令用唯一 ID 分发，取消不关闭其他调用共享的连接。读取响应遵循请求 context；UTF-8 分块最多 64 KiB，编码/BiDi 队列最多 8 块 credit，但 XHR 原生 `responseText` 仍累积完整响应。512 KiB 不是浏览器或整进程内存上限，见 [运行时内存](memory.md)。

### 数据目录以外的落盘

| 位置 | 内容 | 写入时机 | 删除时机 |
| --- | --- | --- | --- |
| 用户缓存目录 `AIStudio2API/runtime-leases/<账户>.lock` | 同一账户只由一个进程运行 WAA runtime 的文件锁，空文件 | 账户 runtime 启动 | 保留，每个用过的账户一个；删除程序后由用户手动删除 |
| `%LocalAppData%\AIStudio2API\WebView2\` | Windows 桌面版的 WebView2 数据 | 桌面版打开窗口 | 保留；删除程序后由用户手动删除 |
| 临时目录 `aistudio-camoufox-*` | Camoufox Worker 的临时 profile | Worker 启动 | Worker 关闭时；进程被强制结束留下的在生成服务下次启动时 |
| 临时目录 `aistudio2api-account-login-*` | 账户页浏览器登录的 profile | 开始登录 | 登录结束时；遗留的同上 |
| 临时目录 `aistudio2api-pairing-*`、`aistudio2api-account-verify-*`、`aistudio2api-login-*` | 配对指纹、账户验证与 `setup` 登录的临时文件 | 对应操作开始 | 操作结束时 |
| 临时目录 `aistudio2api-abe-*`、`aistudio2api-webdata-*` | Windows 从 Chrome 导入时的临时 Chrome profile 与 Web Data 副本 | 导入开始 | 导入结束时，见表下说明 |
| 临时目录 `aistudio2api-upload-*` | Files API 分段上传的缓冲 | 第一段到达 | 上传完成或会话过期时 |
| 临时目录 `MicrosoftEdgeWebview2Setup-*.exe`、`aistudio2api-*.deb` | WebView2 引导程序、Linux 桌面版更新包 | 安装或更新开始 | 安装结束时 |
| `HKCU\...\Run`、`~/.config/autostart/`、macOS 登录项 | 开机自启动 | 托盘菜单打开开关 | 关闭开关时，见“开机自启动”；退出程序时保留，开着开关删除程序会留下指向原路径的项 |
| 开始菜单、跳转列表与通知注册表中指向本产品 Camoufox 的项 | Camoufox 运行时由 Firefox 自动创建 | Camoufox 运行 | 生成服务每次启动时 |

从 Chrome 导入的临时 Chrome 的子进程仍占用 profile 文件时，等其退出后删除，最多等 5 秒。

`requests.db`、`states.db` 与 `prompts.db` 没有版本号，打开时由 `internal/sqlitedb` 按代码中的建表语句同步：

- `PRAGMA user_version` 保存 schema、派生表清单与 SQLite schema version 的指纹；没有迁移回调且指纹相同时跳过比对，有回调时仍执行同步与迁移
- 指纹不同时在内存库中建出目标结构，为已有表补上缺少的列（`ALTER TABLE ADD COLUMN`，新增列须有默认值或可为空）
- 定义变化的索引与可由账本重建的汇总表（`requests.db` 的 `hours`、`days`、`attempt_hours`、`attempt_days`）删除重建；迁移回调在新 schema 建立后、旧对象删除前复制状态或重建汇总，schema、数据迁移、旧对象清理与指纹写入在同一事务内完成，失败回滚
- 已有列的类型与约束不改写；表改名或拆分需要显式迁移回调保留数据，例如旧 `states` 到 `nodes` 的迁移。没有迁移的旧表、索引、视图与触发器若不在建表语句中则删除，不保证其数据保留
- 旧版本打开新版本写过的库时，新版本新增的表被删除，新增的列保留；写入 `requests` 时写明列名，新增的列取默认值；v0.4.0 及更早版本按列的位置写入，打开新版本写过的库后无法记录请求

## 3. 配置、账户和持久状态

程序从当前目录读取可选的 `.env`。进程环境变量覆盖同名配置，设置页不可改写。唯一例外是 `PROXY_API_KEY`：在 Web 显式修改或清空密钥时，程序在本地 `.env` 写入 `PROXY_API_KEY_WEB_OVERRIDE=true`，重启后仍使用保存值；移除标记并重启可恢复环境变量优先。只保存其他设置不会启用此覆盖。密钥列表与有效账户绑定原子更新；环境变量提供的 `API_KEY_ACCOUNTS` 本身仍只读。绑定格式错误或同一已配置 key 的重复绑定拒绝加载与保存，错误不暴露 key 原文，不回退为允许所有账户。

普通无效配置按默认值运行，管理页面顶部与服务日志列出问题。管理端通常只保存非默认值，环境变量锁定项保留原有文件值。`config.Load` 可在读取时精简无注释且包含旧全量键的文件，升级前备份；迁移测试只使用临时副本，不把读取正式配置当作无副作用的验证。

下表列出程序默认值；`.env.example` 显式选择仅 Playground，并关闭 Build 非流式优先、输入续写改写和分轮自动续写。

| 变量 | 作用 | 默认值 |
| --- | --- | --- |
| `AISTUDIO_AUTH_STATES` | 账户文件、目录或逗号分隔的多个路径 | `auth` |
| `LISTEN_ADDR` | HTTP 服务监听地址；端口被 Windows 保留（Hyper-V、WSL2 或 Docker 的 WinNAT 保留端口段）时改用其后第一个可监听的端口，管理页面顶部显示改用的地址 | `127.0.0.1:2048` |
| `PREVIEW_LISTEN_ADDR` | API 试用页 HTML 预览来源的监听地址，只提供 `/shim.html`；端口与 `LISTEN_ADDR` 不同，无法监听时改用同一主机上的空闲端口，实际地址为管理端配置中的 `active_preview_listen_addr`；管理进程重启后生效 | `127.0.0.1:2050` |
| `PROXY_API_KEY` | 公开 API 访问密钥，多个用逗号分隔；Web 保存后立即用于新请求，无需重启 | 空 |
| `API_KEY_ACCOUNTS` | 逗号分隔，每项以最后一个 `:` 分成 `PROXY_API_KEY` 中的 key 与以 `\|` 分隔的账户 ID，该 key 的请求与文件上传只在这些账户中选号，未列出的 key 可用全部账户，不在 `PROXY_API_KEY` 中的项不起作用；与 key 列表一起保存后立即生效，已准入请求的原账户上限不会因后续修改而扩大 | 空 |
| `AUTO_START` | 管理服务就绪后自动启动生成服务；失败记录 `ERROR` 日志，管理服务继续运行，账户与配置以外的原因失败时以 5 秒起、翻倍至 5 分钟的间隔重试，手动启动或停止后不再重试 | `false` |
| `HIDE_DOCK_ICON` | macOS 桌面版以 Accessory 激活策略启动，只显示菜单栏图标；设置页保存后管理页面向桌面壳发送 `dock:hide` 或 `dock:show`，桌面壳在主线程切换激活策略 | `false` |
| `REQUEST_BODY_LOG` | 保存公开 API 的 POST 请求与响应正文，各截断到 64 KiB，只保留最近 1000 条；保存后立即生效 | `false` |
| `LOG_FILE` | 同时把服务日志写入 `runtime/logs/aistudio2api.log`，单文件 10 MB 轮转；保存后立即生效 | `true` |
| `LOG_MAX_TOTAL_MB` | 日志目录总量上限，超出时删除最旧的文件，不小于 20；保存后立即生效 | `500` |
| `ADMIN_AUTH_ENABLED` | 管理员账号密码登录开关 | `false` |
| `ADMIN_USERNAME` | 管理员账号 | `admin` |
| `ADMIN_PASSWORD` | 管理员密码 | 空 |
| `PROXY` | 全局出口代理或代理池 | 空 |
| `INIT_TIMEOUT` | 单账户初始化超时 | `2m` |
| `REQUEST_TIMEOUT` | 上游连续没有数据的最长时间；从请求开始计时，每次收到上游数据重新计时，持续输出时不限制总时长 | `30m` |
| `WARM_WORKER_LIMIT` | 常驻预热账户数，0 表示按需启动 | `0` |
| `MAX_ACTIVE_WORKERS` | 活动 Worker 容量上限，必须为正数且不小于热池目标 | `1` |
| `WARM_STARTUP_CONCURRENCY` | 同时冷启动的 Worker 数，两种后端均适用；常驻预热逐个启动 | `1` |
| `PER_ACCOUNT_CONCURRENCY` | 单账号同时执行的请求数 | `1` |
| `ROUTING_STRATEGY` | 账户轮询 `round-robin` 或粘性优先 `fill-first` | `round-robin` |
| `ACCOUNT_ORDER` | 逗号分隔的账户 ID，`fill-first` 依次使用并按此顺序预热，未列出的账户排在后面并按 ID 排序；保存后立即生效 | 空 |
| `MAX_ACCOUNT_SWITCHES` | 一个请求因上游 403、404、5xx、连接断开、首字超时等非额度失败换号的次数上限，`0` 为不换号；登录失效与额度失败不计入；保存后立即生效 | `3` |
| `ACCOUNT_SWITCH_INTERVAL` | 同一请求从上个账户失败到尝试下个账户的最短间隔，`off` 不等待，正整数为秒数；切往冷备 Worker 时只在启动前等待，客户端断开即取消 | `off` |
| `MAX_QUOTA_SWITCHES` | 同一请求因额度用尽（429）换号的独立上限：`off` 不限，`0` 不换，正整数为允许的换号次数；用尽后返回最后一次 429 | `off` |
| `MAX_HIGH_DEMAND_SWITCHES` | 上游 503 后的换号次数上限，`shared` 与 `MAX_ACCOUNT_SWITCHES` 共用，`0` 直接返回 503，正整数为独立上限 | `shared` |
| `UPSTREAM_CHANNELS` | 保留 Playground 与 Build 固定入口；旧 Build 代理的生成已被上游停用，返回其原始错误 | `playground,build` |
| `MODEL_MAPPING` | 逗号分隔，每项以最后一个 `:` 分成别名与模型 ID；保存后用于新请求与模型列表 | 空 |
| `MODEL_CHANNELS` | 逗号分隔，每项以最后一个 `:` 分成模型 ID 与通道 `playground` 或 `build`；保存后立即生效 | 空 |
| `MODEL_ACCOUNTS` | 逗号分隔，每项以最后一个 `:` 分成模型 ID 与以 `\|` 分隔的账户 ID，该模型的自动选号只在这些账户中进行并与 `API_KEY_ACCOUNTS` 取交集，指定账户与绑定文件的请求不受限，未列出的模型可用全部账户；保存后立即生效 | 空 |
| `MODEL_GROUPS` | 逗号分隔，每项为 `组名:模型 ID\|模型 ID`，模型列表有序；公开组名，当前账户按顺序选择受支持且未冷却的模型，组内模型用尽后再换号，响应写明实际模型；保存后立即生效 | 空 |
| `HIDE_MODELS` | 逗号分隔的模型 ID；公开目录和请求都限制这些模型及映射到它们的别名，管理端目录照常列出；保存后立即生效 | 空 |
| `GENERATE_CONTENT_ACCOUNTS` | 逗号分隔的账户 ID；仅对已迁移到后台任务接口的模型改用 `GenerateContent`，不改变 Agent 的路由；保存后立即生效 | 空 |
| `BUILD_NATIVE_NONSTREAM` | 自动路由的非流式请求优先 Build 原生单次调用；固定 URL 优先 | `true`（`.env.example` 为 `false`） |
| `BUILD_CHAT_MODELS` | 关闭时公开 API 不列出或接受 `-build` 对话模型，不改变固定 Build 入口的通道路由；保存后立即生效 | `true` |
| `BUILD_CHAT_PROTOCOL` | `-build` 对话模型使用的上游协议；保存后下一次请求生效 | `auto` |
| `BUILD_CHAT_ACCOUNTS` | 专用于 `-build` 对话模型的账户，逗号分隔；自动选号与模型/API key 绑定取交集，指定账户、绑定文件和无模型操作不受限；保存后立即生效 | 空 |
| `NONSTREAM_KEEPALIVE` | 非流式请求等待结果期间每 10 秒写出一个换行 | `true` |
| `FAKE_STREAM` | 流式请求按非流式取得完整结果后再以流式输出 | `false` |
| `OUTPUT_CONTINUATION_STEP` | 自动续写模型每轮的输出上限，1 到 1048576 的整数；仅 `AUTO_CONTINUATION=true` 时启用分轮生成，保存后用于新请求 | `32768` |
| `YOUTUBE_LINKS` | 用户消息文本中的 YouTube 链接作为视频外部媒体发送 | `false` |
| `FILE_SHARING` | 允许分享上传的文件与生成的视频；`share=true` 在此开关关闭时返回 400 | `false` |
| `FILE_SHARING_UPLOADS` | `FILE_SHARING=true` 时，没有指定 `share` 的上传也分享 | `true` |
| `FILE_SHARING_VIDEOS` | `FILE_SHARING=true` 时，没有指定 `share` 的视频任务也分享结果视频 | `true` |
| `STRIP_THOUGHT_SIGNATURES` | 发往上游前去掉对话历史中的思考签名；保存后用于新请求 | `false` |
| `SEARCH_MODEL_ALIASES` | 为支持搜索的模型提供 `-search` 型号，使用该型号时启用 Google 搜索；保存后用于新请求与模型列表 | `true` |
| `DISCOVER_HIDDEN_MODELS` | 开启后，正常同步时将已确认该账户可用的隐藏模型标为 `hidden: true`，官网列出后使用官方条目；关闭时立即移除隐藏条目，无需重启 | `false` |
| `GOOGLE_SEARCH` | 为 OpenAI、Anthropic、Gemini 与 Interactions 的生成请求启用 Google 搜索，包含普通型号与携带函数工具的请求；保存后用于新请求 | `false` |
| `ANTI_TRUNCATION` | 公开 `抗截断-` 模型变体开关；目录、生成与计数请求在管理页保存后立即使用新值，与自动续写独立 | `false` |
| `CONTINUATION_REWRITE` | 以 assistant 轮结尾的请求在不支持原生续写的模型上改写为续写请求，规则见 [协议规范](protocol.md)；保存后用于新请求 | `true` |
| `AUTO_CONTINUATION` | Playground 分轮自动续写；关闭时不再发下一轮，管理页保存立即生效，包括尚未触发下一轮的在途请求；与输入前缀改写独立 | `true` |
| `CONTINUATION_PROMPT` | 改写时与末尾 assistant 正文一起写入系统指令的续写提示词；键存在且为空时末尾 assistant 正文作为最后一轮 user；保存后用于新请求 | 内置英文续写句 |
| `THINKING_GUARD` | 独立思考引导，仅作用于支持思考的文本生成，强度至多 `low`、预算至多 1024 token，不抬高更低设置，非文本请求不变；保存后用于新请求 | `false` |
| `SILLYTAVERN_API_KEYS` | 指定 `THINKING_GUARD` 与 `USER_MESSAGE_REWRITE` 生效的已配置 API key；以逗号分隔，未指定有效 key 时作用于所有请求 | 空 |
| `USER_MESSAGE_REWRITE` | 仅改写 user 消息文本中的中文，不改 tools、assistant 或非文本内容；`off`、`traditional`、`martian`，并追加默认简体中文回复指令；保存后用于新请求 | `off` |
| `FIRST_EVENT_HEDGE` | 首字超时备用请求：`off`、`auto`（各模型与通道近 24 小时原请求首字等待的 p95）或正整数秒 | `off` |
| `FIRST_EVENT_HEDGE_MODELS` | 发起备用请求的模型 ID，逗号分隔；留空时为目录能力含 `output_continuation` 的模型，显式保存的 ID 保留；仍受空闲 Worker 和单账户并发预算约束 | 空 |
| `FIRST_EVENT_TIMEOUT` | `off` 或正整数秒；每次尝试从取得账户起到首个语义事件独立计时，到时取消并换号，计入换号上限、不冷却账户，无可换账户时返回 504；不适用于后台请求或 Agent 目标 | `off` |
| `WAA_BACKEND` | WAA 后端 `camoufox` 或 `spidermonkey`，旧配置 `go` 自动迁移 | `spidermonkey` |
| `CAMOUFOX_HEADED` | 以可见窗口启动 Camoufox；无图形界面时按无头运行 | `false` |
| `CAMOUFOX_BROWSER_MODE` | `isolated` 为每个账户独立浏览器，`shared` 在共享浏览器中隔离各账户；两种方式均支持有头模式，保存后等受影响账户在途请求结束再切换 | `isolated` |
| `CAMOUFOX_PATH` | 自定义 Camoufox 可执行文件或安装目录，优先于 `CAMOUFOX_VERSION`；停止再启动生成服务后生效 | 空 |
| `CAMOUFOX_VERSION` | `Mag1cFall/camoufox` 浏览器 Release 标签，下载到 `runtime/camoufox-versions/<版本>/`；停止再启动生成服务后生效 | 空 |
| `MEDIA_OUTPUT` | Chat Completions 与 Messages 正文中生成媒体的引用方式 `inline` 或 `url` | `inline` |
| `MEDIA_BASE_URL` | 媒体 URL 的服务地址，`http` 或 `https`；留空时取请求的协议与 Host | 空 |

`LISTEN_ADDR` 与 `PREVIEW_LISTEN_ADDR` 使用 `host:port`，端口范围为 `1..65535`。时长和容量必须为正值，但 `WARM_WORKER_LIMIT` 允许为 0；`MAX_ACCOUNT_SWITCHES` 为非负整数，`WARM_STARTUP_CONCURRENCY` 范围为 `1..MAX_ACTIVE_WORKERS`。没有设置常驻数或启动并发时，默认值不会超过活动上限；显式设置仍按范围校验。代理使用 `http`、`https` 或 `socks5` origin，可带 `user:password@`；命令行 `--auth` 与 `--proxy` 覆盖启动生成服务时读取的保存值。

`BUILD_CHAT_PROTOCOL` 取值 `auto`（默认，按账户页面启动数据 `TSDtV` 标志 `45831005` 自适应选择，缺省走 `legacy` 并告警一次）、`agency`（固定走 `AppletGenerationService/StreamRunAgentTask`）或 `legacy`（固定走 `MakerSuiteService/CodeAssistantOffline`）；无效值提示并按 `auto` 运行，出错不回退到另一套协议；保存后下一次请求生效。

- `LISTEN_ADDR`：HTTP 服务监听地址；端口被 Windows 保留（Hyper-V、WSL2 或 Docker 的 WinNAT 保留端口段）时改用其后第一个可监听的端口，管理页面顶部显示改用的地址
- `PREVIEW_LISTEN_ADDR`：只提供 `/shim.html`；端口与 `LISTEN_ADDR` 不同，无法监听时改用同一主机上的空闲端口，实际地址为管理端配置中的 `active_preview_listen_addr`；管理进程重启后生效
- `PROXY_API_KEY`：多个用逗号分隔；保存后立即生效
- `API_KEY_ACCOUNTS`：逗号分隔，每项以最后一个 `:` 分成 `PROXY_API_KEY` 中的 key 与以 `|` 分隔的账户 ID，该 key 的请求、文件与视频资源只在这些账户范围内生效；未列出的 key 可用全部账户；只有 `PROXY_API_KEY` 中的 key 的项起作用；保存后立即生效，在途请求沿用准入时的账户绑定
- `AUTO_START`：失败时记录 `ERROR` 日志，管理服务继续运行；账户与配置以外的原因失败时以 5 秒起、翻倍至 5 分钟的间隔重试，手动启动或停止后结束重试
- `HIDE_DOCK_ICON`：macOS 桌面版以 Accessory 激活策略启动，只显示菜单栏图标；设置页保存后管理页面向桌面壳发送 `dock:hide` 或 `dock:show`，桌面壳在主线程切换激活策略
- `REQUEST_BODY_LOG`：保存 POST 请求与响应正文，各截断到 64 KiB，只保留最近 1000 条；保存后立即生效
- `LOG_FILE`：写入 `runtime/logs/aistudio2api.log`，单文件 10 MB 轮转；保存后立即生效
- `LOG_MAX_TOTAL_MB`：超出时删除最旧的文件，不小于 20；保存后立即生效
- `ADMIN_PASSWORD`：开启登录时必填
- `PROXY`：setup 与未设置账户代理时使用的出口，多个代理用逗号分隔组成代理池；留空时生成服务使用系统代理
- `REQUEST_TIMEOUT`：从请求开始计时，每收到一次上游数据重新计时，上游仍在输出的请求不受总时长限制
- `MAX_ACTIVE_WORKERS`：必须不小于热池目标
- `WARM_STARTUP_CONCURRENCY`：两种后端均限制按需扩容时的冷启动数，常驻预热逐个启动
- `ROUTING_STRATEGY`：账户轮询 `round-robin` 或粘性优先 `fill-first`
- `ACCOUNT_ORDER`：逗号分隔的账户 ID，`fill-first` 依次使用并按此顺序预热，未列出的账户排在后面并按 ID 排序；保存后立即生效
- `MAX_ACCOUNT_SWITCHES`：一个请求因上游 403、404、5xx、连接断开、首字超时等非额度失败换号的次数上限，`0` 为不换号，登录失效与额度失败不计入；保存后立即生效
- `UPSTREAM_CHANNELS`：`playground`、`build`（旧通道，上游已停用其生成），逗号分隔
- `MODEL_MAPPING`：逗号分隔，每项以最后一个 `:` 分成别名与模型 ID；保存后立即生效
- `MODEL_CHANNELS`：逗号分隔，每项以最后一个 `:` 分成模型 ID 与通道 `playground` 或 `build`；保存后立即生效
- `MODEL_ACCOUNTS`：逗号分隔，每项以最后一个 `:` 分成模型 ID 与以 `|` 分隔的账户 ID，该模型的自动选号只在这些账户中进行并与 `API_KEY_ACCOUNTS` 取交集；指定账户与绑定文件的请求不受此限制；未列出的模型可用全部账户；保存后立即生效
- `MODEL_GROUPS`：逗号分隔，每项以最后一个 `:` 分成组名与以 `|` 分隔的有序模型 ID；组名公开在 `/v1/models`，选号时在当前账户按顺序取首个未冷却且受支持的模型，组内模型在该账户用尽后再换号，响应写明实际使用的模型；保存后立即生效
- `HIDE_MODELS`：逗号分隔的模型 ID，可带 `models/` 前缀；公开目录去掉这些模型与指向它们的 `MODEL_MAPPING` 别名，生成、计数、embedding、Live、视频与转录请求解析别名与后缀后命中时返回 404；管理端目录照常列出；保存后立即生效
- `GENERATE_CONTENT_ACCOUNTS`：逗号分隔的账户 ID；模型目录 field 79 为 kind `2` 且 background 为真（`interaction_model` 与 `interaction_task`）的模型在这些账户上改走 `GenerateContent`，其余模型与账户不变；保存后立即生效
- `BUILD_NATIVE_NONSTREAM`：启用 Build 通道时，非流式请求优先选择 Build 原生单次调用
- `BUILD_CHAT_MODELS`：为 `false` 时公开目录不列出 `-build` 条目，`-build` 模型的请求返回 404；管理端目录照常列出；保存后立即生效
- `BUILD_CHAT_PROTOCOL`：`-build` 对话模型使用的上游协议，取值 `auto`（默认，按账户页面启动数据 `TSDtV` 标志 `45831005` 自适应选择，缺省走 `legacy` 并告警一次）、`agency`（固定走 `AppletGenerationService/StreamRunAgentTask`）或 `legacy`（固定走 `MakerSuiteService/CodeAssistantOffline`）；无效值提示并按 `auto` 运行，出错不回退到另一套协议；保存后下一次请求生效
- `BUILD_CHAT_ACCOUNTS`：逗号分隔的账户 ID；其中有号池现有的账户且 `BUILD_CHAT_MODELS` 开启时，`-build` 模型的自动选号只在这些账户中进行，其余模型的自动选号排除这些账户，再与 `MODEL_ACCOUNTS`、`API_KEY_ACCOUNTS` 取交集；指定账户与绑定文件的请求、没有模型的操作（文件上传、目录读取）不受此限制；保存后立即生效
- `NONSTREAM_KEEPALIVE`：非流式请求等待结果期间每 10 秒写出一个换行
- `FAKE_STREAM`：流式请求按非流式取得完整结果后再以流式输出
- `OUTPUT_CONTINUATION_STEP`：每轮最多输出的 token 数，1 到 1048576，默认 32768 与官网相同，规则见 [协议规范](protocol.md)「自动续写」；保存后下一次请求生效
- `YOUTUBE_LINKS`：用户消息文本中的 YouTube 链接作为视频外部媒体发送
- `STRIP_THOUGHT_SIGNATURES`：发往上游前去掉对话历史中的思考签名，函数调用带 `skip_thought_signature_validator`；保存后立即生效
- `SEARCH_MODEL_ALIASES`：为支持搜索的模型提供 `-search` 型号，使用该型号时启用 Google 搜索；保存后立即作用于新请求
- `DISCOVER_HIDDEN_MODELS`：把官网推荐模型页指向而 `ListModels` 没有列出的模型加入账户目录；保存后立即生效
  - 同步账户模型目录时，从账户页面载入的官网前端主程序中找出这些模型，经上游 `CountTokens` 确认可用后加入
  - 条目复制自同类已列出的推荐模型，ID 与名称为模型 ID，并带 `hidden: true`
  - 模型被 `ListModels` 列出后使用官方条目
- `GOOGLE_SEARCH`：为 OpenAI、Anthropic、Gemini 与 Interactions 的生成请求启用 Google 搜索，包含普通型号与携带函数工具的请求；保存后立即作用于新请求
  - Google 按账户限制每天声明 Google 搜索的请求次数（常见为 100 次），各模型合计，模型没有实际搜索也算一次；管理页面“号池额度”按账户展开后，列出当日已用的次数，用完时写明恢复时间
  - 用完的账户当天只跳过带搜索的请求，不带搜索的请求照常使用该账户
  - 带搜索的请求换到其他账户，不会去掉搜索再发；模型组中带搜索的模型在用完的账户上都跳过
  - 所有账户都用完时返回 429，并写明是搜索额度
- `CONTINUATION_REWRITE`：以 assistant 轮结尾的请求在不支持原生续写的模型上改写为续写请求，规则见 [协议规范](protocol.md)；保存后立即生效
- `CONTINUATION_PROMPT`：改写时与末尾 assistant 正文一起写入系统指令；键存在且为空时，末尾 assistant 正文作为最后一轮 user；保存后立即生效
- `FIRST_EVENT_HEDGE`：`off`、`auto`（各模型与通道近 24 小时原请求首字等待的 p95）或正整数秒
- `FIRST_EVENT_HEDGE_MODELS`：模型 ID，逗号分隔；留空时为目录能力含 `output_continuation` 的模型
- `FIRST_EVENT_TIMEOUT`：`off` 或正整数秒，每次尝试从取得账户起到首个语义事件的上限；保存后立即生效
- `WAA_BACKEND`：`spidermonkey` 或 `camoufox`
- `CAMOUFOX_HEADED`：`true` 或 `false`（默认 `false`），仅 `WAA_BACKEND=camoufox` 时生效；开启后以可见窗口启动 Worker，可与 `isolated` 或 `shared` 自由组合，无图形界面（无 `DISPLAY`/`WAYLAND_DISPLAY` 或容器环境）时记录日志并按无头运行；保存后下一次请求生效，账户有在途请求时待在途请求结束后切换
- `CAMOUFOX_BROWSER_MODE`：`isolated`（默认，每个账户独立浏览器）或 `shared`（多个账户共用一个浏览器进程，每个账户独立容器、独立指纹、独立代理与独立窗口），仅 `WAA_BACKEND=camoufox` 时生效；保存后下一次请求生效，账户有在途请求时待在途请求结束后切换
- `CAMOUFOX_PATH`：可执行文件本体或安装目录，留空使用托管目录，与 `CAMOUFOX_VERSION` 同时填写时以路径为准，规则见 [Camoufox 的定位顺序](#1-环境首次配置与启动)；保存后停止再启动生成服务生效
  - 管理端经 `GET /api/camoufox/local` 自动识别本机安装：托管目录、`CAMOUFOX_INSTALL_DIR`、Python 与 npm 包 `camoufox`、`camoucat` 的下载目录、Playwright 缓存目录及 `PATH`
  - 也可以浏览选择：桌面版用 `POST /api/paths/pick`，浏览器端用 `GET /api/paths?kind=camoufox`
- `CAMOUFOX_VERSION`：`Mag1cFall/camoufox` 的浏览器 Release 标签（可带或不带前导 `v`，留空使用内置版本），下载到 `runtime/camoufox-versions/<版本>/`；管理端经 `GET /api/camoufox/versions` 获取全部浏览器 Release 标签并标记是否与内置主版本一致；保存后停止再启动生成服务生效

`OUTPUT_CONTINUATION_STEP` 的分轮规则见 [自动续写](protocol.md#自动续写)。`FILE_SHARING` 开启后，上传文件与生成视频以 Drive 的 anyone/reader 权限分享，结果带 `drive_link`（Gemini 为 `driveLink`）；`share` 可覆盖单次上传或视频任务的默认分享选择，权限设置失败时删除已上传文件并返回错误，详细行为见 [协议规范](protocol.md)。

`BUILD_CHAT_ACCOUNTS` 包含号池现有账户且 `BUILD_CHAT_MODELS` 开启时，`-build` 模型的自动选号只在这些账户中进行，其余模型的自动选号排除这些账户，再与 `MODEL_ACCOUNTS`、`API_KEY_ACCOUNTS` 取交集；指定账户、绑定文件和没有模型的操作（文件上传、目录读取）不受此限制。留空时全部账户共用。

`GET /api/config` 与 `PUT /api/config` 同时暴露保存值和当前生效值：

| 字段 | 语义 |
| --- | --- |
| `auth_states`、`waa_backend` | 下次启动生成服务时读取；仅在服务运行中且相关配置不同时需要重启生成服务 |
| `camoufox_headed`、`camoufox_browser_mode` | 保存后作用于新请求；受影响账户在途请求结束后切换 Worker，两种浏览器方式均支持有头模式，无需重启生成服务 |
| `proxy` | 保存后更新默认代理与代理池；受影响的 Worker 等在途请求完成后再换绑 |
| `init_timeout`、`request_timeout` | 新启动的 Worker 和新请求使用保存后的超时值，不重置正在进行的计时 |
| `warm_worker_limit`、`max_active_workers`、`warm_startup_concurrency`、`per_account_concurrency` | 保存后立即作用于当前生成服务的容量参数 |
| `max_account_switches`、`account_switch_interval`、`max_quota_switches`、`max_high_demand_switches` | 换号判断使用保存后的非额度错误换号上限、最短间隔、额度与高负载换号上限 |
| `routing_strategy`、`account_order`、`model_channels`、`model_accounts`、`model_groups` | 保存后立即应用的路由策略、账户顺序、模型通道、账户约束与有序模型组；固定 URL 仍优先 |
| `upstream_channels`、`build_native_nonstream` | 新请求使用保存后的通道启用范围及自动路由非流式偏好，固定 URL 不跨通道回退 |
| `build_chat_models`、`build_chat_protocol`、`build_chat_accounts` | 新请求使用保存后的 Build 对话模型开关、上游协议选择与专用账户约束，不改变固定 URL 的通道约束 |
| `camoufox_path`、`camoufox_version` | 下一次启动生成服务时使用的自定义 Camoufox 路径与下载版本（`GET /api/config` 同时返回 `camoufox_builtin_version`、`camoufox_firefox_major`、`camoufox_active_version`、`camoufox_version_warning` 与 `camoufox_unavailable_features`） |
| `nonstream_keepalive`、`fake_stream` | 保存后立即作用于新请求的非流式保活与假流式设置 |
| `youtube_links`、`strip_thought_signatures` | 新请求使用保存后的 YouTube 链接识别与历史思考签名剥离设置 |
| `search_model_aliases` | 保存后立即作用于新请求与模型列表的搜索后缀型号开关 |
| `discover_hidden_models` | 关闭时立即移除隐藏条目；开启后由正常目录刷新应用，不因保存额外扫描 |
| `google_search` | 保存后立即作用于新请求的全模型 Google 搜索开关 |
| `continuation_rewrite`、`continuation_prompt` | 新请求使用保存后的末尾 assistant 轮改写开关与提示词 |
| `anti_truncation`、`auto_continuation` | 两个独立热开关；保存后立即生效，旧客户端省略 `auto_continuation` 时保留当前值 |
| `output_continuation_step` | 新请求使用保存后的每轮输出 token 上限，不覆盖 `auto_continuation` 的独立开关 |
| `file_sharing`、`file_sharing_uploads`、`file_sharing_videos` | 保存后用于新文件上传与视频任务的分享权限与默认选择 |
| `proxy_api_key`、`api_key_accounts` | 保存后同时热更新的认证 key 列表与账户绑定；`APIKeys` 回调为每个请求读取一致快照，已准入请求保留原账户上限 |
| `first_event_hedge`、`first_event_hedge_models`、`first_event_timeout` | 保存后用于新请求的首字备用请求策略、模型范围与单次首字超时 |
| `media_output`、`media_base_url` | 保存后立即作用于新请求的媒体引用方式与媒体服务地址 |
| `model_mapping` | 保存后立即作用于新请求与模型列表的模型别名映射 |
| `thinking_guard`、`user_message_rewrite` | 独立选项，保存后作用于新请求；默认 `false` / `off`，不影响非文本内容 |
| `auto_start` | 下一次启动管理进程时是否自动启动生成服务 |
| `hide_dock_icon` | macOS 桌面版是否隐藏 Dock 图标，保存后立即生效 |
| `request_body_log` | 保存后立即决定是否保存请求与响应正文 |
| `log_file`、`log_max_total_mb` | 保存后立即开关日志文件并按新的总量上限轮转 |
| `admin_auth_enabled`、`admin_username`、`admin_password` | 管理登录保存后立即生效；密码只写，省略则保留现值。启用登录或更改凭据会撤销旧会话并为当前浏览器签发新会话；只有本机回环访问可关闭登录 |
| `admin_password_set` | 是否已配置管理密码 |
| `listen_addr`、`preview_listen_addr` | 保存的管理监听地址与预览来源地址，管理进程重启后生效 |
| `active_listen_addr`、`active_proxy_api_key` | 当前生效的监听地址和 API 密钥 |
| `active_preview_listen_addr` | 当前管理进程实际使用的预览来源地址 |
| `reserved_listen_addr` | 被 Windows 保留而改用 `active_listen_addr` 的监听地址，没有改用时为空 |
| `active_proxy` | 当前生成服务使用的出口，代理池为逗号分隔的全部代理，`proxy` 为空时为系统代理，没有系统代理时为空 |
| `proxy_pool` | 当前生成服务的代理池：每个代理的地址、是否可用、绑定账户数、最近检测时间与最近错误 |
| `active_requests` | 当前生成服务进行中的请求数 |
| `management_restart_required` | 仅在保存的管理或预览监听配置改变时为真；自动改用其他可用端口本身不触发此标记 |
| `service_restart_required` | 生成服务运行中，且保存的 `waa_backend`、`auth_states`、`camoufox_path` 或 `camoufox_version` 与当前生成服务实例不同 |
| `environment` | 由进程环境变量管理的配置键；`PROXY_API_KEY` 是唯一可在 Web 显式覆盖的例外 |
| `invalid` | 取值无效而按默认值运行的项，每项为 `key`、`value` 与 `reason` |

`PROXY` 含多个代理时组成代理池。账户出口的优先级为账户代理、代理池绑定、系统代理、直连。

`PUT /api/config` 校验配置后通过临时文件、`Sync` 和原子替换保存，再发布新值，不自动启停服务。大多数设置用于下一次请求；直接编辑 `.env` 或仅调用 `GET /api/config` 不等同于在设置页保存。新请求读取一致的密钥与账户绑定快照；已准入请求的原账户上限与后续绑定取交集，不因 key 轮换或撤销而扩大权限。迁移保留显式请求超时、`UPSTREAM_CHANNELS=playground,build`、正数热池与用户并发配置。

`PROXY` 留空时跟随系统代理的变化：

- 启动预热到首个 Worker 就绪前，每秒读取一次系统代理；之后在请求遇到网络错误时重新读取
- 读到的代理与正在使用的不同时换用，并重建受影响账户的 Worker；正在预热的 Worker 立即以新出口重新启动
- 系统代理被清空时，直连能连上 AI Studio 才换成直连，否则留在原代理上

启动时网络不通使整轮预热失败后，服务每 5 秒检查一次出口，连通后继续预热。

分配：

- 启动生成服务时，在载入页面与预热 Worker 之前，先经每个代理建立到 `aistudio.google.com:443` 的隧道检测（15 秒超时），检测失败的代理不参与分配
- 未设置账户代理的账户保留运行状态 `proxy` 中仍可用的绑定，其余账户依次绑定到绑定账户最少的可用代理并写入运行状态
- 添加或导入账户时，登录使用该账户将绑定的代理

故障与改绑：

- 生成请求或 Worker 启动经代理出现网络错误时，错误累计到请求发出或 Worker 启动时账户绑定的代理，成功一次清零；网络错误包括 Go 传输层错误、页面 `NetworkError`，以及 Worker 载入 AI Studio 期间连不上代理
- 连续 3 次且存在其他可用代理时，该代理标为不可用，其账户改绑到其他可用代理，并在独占租约下按新出口重建请求头客户端与 Worker；只有一个代理时网络错误不改绑
- 代理池每 5 分钟重新检测全部代理：检测失败的代理标为不可用，每次检测后绑定在不可用代理上的账户改绑到可用代理，检测成功的代理重新参与新账户的分配
- 在管理端清空账户代理时，账户原有的代理池绑定不可用则先改绑到可用代理，再按新出口重建请求头客户端与 Worker


管理登录开启后，`/api` 使用独立的 HttpOnly、SameSite=Strict 会话 Cookie：

- 登录有效期为 12 小时；登录时勾选“30 天内保持登录”的会话有效期为 30 天，保存在 `runtime/admin-sessions.json`，管理进程重启后仍有效
- 退出登录撤销会话并结束它的管理 SSE 订阅

登录关闭时，管理 API 使用回环来源与回环 Host 校验，带 `Forwarded`、`X-Forwarded-For` 或 `X-Real-IP` 头的请求按远程访问拒绝。不加转发头并把 `Host` 改写为回环地址的反向代理（nginx `proxy_pass http://127.0.0.1:2048;` 的默认配置）与本机访问无法区分，这样部署时开启管理登录。远程管理通过 HTTPS 反向代理，代理保留 `Host` 并设置 `X-Forwarded-Proto: https`。生成 API 的访问密钥独立配置。

反向代理去掉子目录后转发时，服务可以放在任意子目录下（nginx 示例见 README）：

- 入口页的 `<base>` 由服务按请求路径写成回到根目录的相对地址，资源以相对地址构建
- `web/src/base.ts` 从 `document.baseURI` 取得子目录，接口、WebSocket、路由与“接入”页的地址都经它拼接；`localStorage` 的键名带上子目录，根路径的键名不带前缀
- 返回给客户端的绝对地址（`X-Goog-Upload-URL`、视频下载地址、`MEDIA_BASE_URL` 为空时的媒体地址）与登录 Cookie 的 Path 带上 `X-Forwarded-Prefix` 的值
- 子目录下的管理页面自己带这个头，代理没有设置时登录与页面内的媒体照常可用；外部客户端的上传与下载地址需要代理设置它

生成服务启动顺序如下。源码中的 `generation` 表示一次 Stop/Start 创建的生成服务实例：

```text
PUT /api/config
  -> 校验并原子写入 .env
  -> 发布热配置，返回 saved/active 差异与 active_requests；不会自动重启

POST /api/control/restart
  -> 先 stop 再 start；不会重启管理进程，可能中断活动请求

POST /api/control/stop
  -> 取消账户任务、LAUNCHING、活动请求与后台扩容中的 Worker 启动
  -> 等待模型目录刷新退出并关闭当前 Worker
  -> 管理监听器继续提供 /api 与页面

POST /api/control/start
  -> 完成当前已停止实例的清理
  -> 重新读取 .env 并应用命令行 --auth/--proxy 覆盖
  -> 创建并启用新的生成服务实例
  -> 从账户目录的 catalog.json 建立模型目录
  -> 有缓存目录：立即预热 WAA Worker，首个 Worker 有结果后读取 enabled 且处于 ready、busy 或 cooldown 的账户中目录缓存缺失或最近一次同步已满 24 小时的账户的页面目录
  -> 无缓存目录：同时读取全部 enabled 且处于 ready、busy 或 cooldown 的账户的页面目录，等待首个非空真实目录后预热 WAA Worker
  -> 首个 Worker 就绪后进入 RUNNING；可预热的账户全部处于冷却时直接进入 RUNNING，冷却结束后预热；首轮目录同步完成前没有可预热账户时，同步完成后再预热一次
  -> WARM_WORKER_LIMIT=0 时跳过常驻预热；目录页面与请求 Worker 共用预算
  -> 剩余目录同步与热池预热继续在后台运行
```

配置读取、校验、生成服务实例创建失败或启用前取消时，当前已停止实例保持不变。切换到新实例后启动失败时，该实例进入 `STOPPED`，管理端返回结构化错误。

模型目录缓存与预热：

- 账户的 ListModels 响应与 Build 模型目录在每次成功刷新后写入账户目录的 `catalog.json`；载入账户时只采用目录指纹与 `runtime-state.json` 一致的缓存，新的生成服务实例用上次同步的目录立即预热，请求编码所需的模型条目也从缓存恢复
- `catalog.json` 同时记录同步时刻；启动时只在后台刷新没有一致缓存或最近一次同步已满 24 小时的账户，其余账户沿用缓存，由每 24 小时的巡检刷新
- 预热逐个启动账户的 Worker：候选账户的目录就绪后启动，上一个 Worker 启动结束后再启动下一个

模型目录刷新与当前生成服务共用 context（Go 取消信号）。启动失败、取消或 Stop 后等待刷新退出的上界为 2 秒；未完成的 lifecycle transition（启动或停止操作）最多等待 12 秒。超时与 Worker 清理错误通过 `errors.Join` 保留在同一错误链中。

每个账户目录包含：

| 文件 | 内容 | 生命周期 |
| --- | --- | --- |
| `account.json` | label、enabled、proxy、locale、timezone、auth_user | 创建或编辑账户时写入 |
| `storage-state.json` | Cookie、localStorage 与可选 Chrome OAuth/DBSC 续签材料 | 合并 `Set-Cookie`、Camoufox 中登录 Cookie 变化、DBSC 刷新或认证续签后原子写回 |
| `camoufox-fingerprint.json` | 账户固定的浏览器指纹、语言、时区与点击和粘贴的事件节奏 | 首次运行生成，空值、窗口几何与字体按 Camoufox 官方启动器规则规范化，语音、WebGL 与媒体设备按真实 Windows 用户的分布生成，事件节奏按官网页面上可信点击与粘贴的事件间隔分布生成；重新登录和 WAA runtime 继续复用 |
| `runtime-state.json` | 权益等级、模型资格、冷却与资源账户绑定 | 权益同步、首次模型结果或资源变化后原子写回 |
| `catalog.json` | 最近一次同步的 ListModels 响应、Build 模型目录、官网隐藏模型与同步时刻 | 每次目录刷新成功后原子写回 |
| `camoufox-cache/` | 该账户 Camoufox 的 HTTP 磁盘缓存（上限 32 MB，JS 字节码以 zlib 压缩存放） | WAA runtime 运行期间独占写入，随账户目录删除 |

`runtime-state.json` 的 `model_access` value 为 `{state,checked_at,reason?}`，成功状态为 `verified`；`cooldowns` value 为 `{until,reason?,level?}`，`level` 记录套餐限额的递增档位，旧状态省略时按未递增处理；`resources` value 保存 kind、name、mime、size、purpose、created_at 与可选 video 元数据。Drive file、视频任务、视频产物和 Bidi 恢复 token 保持创建账户粘性。视频任务保存公开 video object 的 model、seconds、size 与 UTC 创建时间，重启后可恢复这些字段及已绑定产物，不恢复未完成的生成。Veo 专用实现已移除，旧未完 Veo 任务不能继续轮询上游执行；已绑定文件仍按原账户读取。

载入账户时，缺少 `account.json` 或 `storage-state.json`、或这两个文件与 `runtime-state.json` 无法读取解析的账户目录被跳过，其余账户照常载入；服务日志记下该目录与原因，管理端账户列表把它列为不可用、原因写明出错的文件，删除它即删除该目录。

`runtime-state.json` 的字段：

| 字段 | value |
| --- | --- |
| `benefit_tier` | 账户权益：`0` Free、`1` Pro、`2` Ultra、`3` Plus |
| `catalog_fingerprint` | 目录指纹，与 `catalog.json` 一致时采用目录缓存 |
| `model_access` | `{state,checked_at,reason?}`，成功状态为 `verified` |
| `cooldowns` | `{until,reason?,level?,fallback?,rejected_size?,rejected_until?,rejected_level?}` |
| `resources` | `{kind?,name?,mime?,size?,purpose?,created_at,video?,alias?,sha256?,video_duration?,used_at?,display_name?,expires_at?}` |
| `proxy` | 从 `PROXY` 代理池分配给账户的代理 |
| `restricted` | Google 拒绝账户使用 AI Studio 的原因与跳转页 |
| `assistant` | Build 写代码助手的应用与续接位置，见 [Build 通道](build.md#5-对话与应用) |

- Drive file、视频任务、视频产物和 Bidi 恢复 token 均保持创建账户粘性
- 视频任务保存的 model、seconds、size 与 UTC 创建时间可在重启后恢复投影，已绑定产物可下载；不恢复未完成的生成

活动请求锁保护跨进程账户租约，短事务锁保护 `runtime-state.json` 合并写回。短事务锁位于 `auth/.leases/<账户>.runtime.lock`，以 25ms 间隔等到锁释放；取得锁后重读磁盘状态，只修改目标字段，原子替换文件，再同步内存与资源索引。取租约时同样在锁内读取所选账户的文件，内容与上次同步或写入时相同则沿用内存状态。接收 context 的资源事务会在取消或 deadline 到达时提前返回。

账户更新以 `account.json` 原子写入为持久提交点。`internal/app` 先准备 `pending`（尚未提交）的固定出口，关闭旧 Worker并锁定该账户的 Worker 配置，再调用 `AccountLease.SaveConfig`；保存成功后依次提交 Worker 配置与固定出口。准备、关闭或保存失败时丢弃 pending 更新；保存后的租约释放错误原样返回，已发布配置继续生效。

账户调度先按每个账户实时 `ListModels` 返回的模型和方法筛选，再选择已经就绪且有并发槽位的 Worker。

Worker 容量由热池目标、活动上限和单账户并发共同约束。冷启动、临时目录页和页面重载都先预留活动与启动槽位；容量已满时，无论热池是否为零，都先关闭可回收的空闲旧 Worker 再启动替代者，不以 pending Worker 绕过峰值限制。旧实例优先选择对请求模型处于冷却的账户，再按最久未用排序。同账户重载需要独占维护窗口；只有预留了额外活动槽位才允许新旧页面短暂共存，否则先关闭旧页再重建，不侵入其他在途请求。失败、取消和关闭会释放新资源，关闭失败的实体继续占用预算并由后续 Stop 重试。

请求只在取得容量槽位时占用冷账户；没有可用槽位时释放账户并重新分类，按相同选择条件先到先服务排队，在租约或 Worker 状态变化时唤醒，直到请求超时。全部候选冷却时，每个请求的冷却排队累计最多 1 分钟；恢复时间超过剩余排队预算时按下文的套餐/每日限额回退规则尝试，不能回退则返回 429 与恢复时间。`WARM_WORKER_LIMIT=0` 时不预热，每 3 秒检查并在约 30 秒空闲后关闭 Worker；正数热池在空闲 5 分钟后关闭超出目标的 Worker。零热池同时释放空闲分词模型，仅在实际释放资源后调用 GC 归还空闲 Go 堆。WAA runtime 租约被其他进程持有时，该账户退出预热与调度候选，首次 5 秒后重新探测，仍被占用则间隔翻倍至最多 1 分钟；每段占用只记一条日志，指定该账户或只有此类账户时返回账户正在使用的错误。

容量设置保存后立即作用于当前生成服务：超过新的 `MAX_ACTIVE_WORKERS` 时关闭额外空闲 Worker，忙碌实例等待请求结束；常驻数调高时补足预热，等待中的启动与请求按新的启动并发/账户并发放行。`WARM_STARTUP_CONCURRENCY` 对 SpiderMonkey 与 Camoufox 均生效，已有 `.env` 的用户配置不被默认值覆盖。

选号顺序：

- `ROUTING_STRATEGY=round-robin` 在同一模型或方法范围内优先选择未用过、其次最久未用的合格账户与通道组合。服务启动时从请求账本恢复最近使用时间和当前配额日的请求数；这是本机使用历史，不是上游剩余额度
- `fill-first` 持续使用 `ACCOUNT_ORDER` 顺序（未列出的账户在后并按 ID 排序）中的首个可用账户，并在并发槽位用满、冷却或不可用时切换
- `fill-first` 时，需同步上传到 Drive 的大附件优先使用已经持有对应 Drive 缓存的合格账户；轮询不因这类附件固定账户
- 会话粘性没有指定账户时，先在有空闲页面的账户中选择，都没有空闲页面时在全部有空槽位的账户中选择；`fill-first` 只在首选账户正在后台新开页面的几秒内先用下一个账户，其余时候留在首选账户
- 已有生成请求在等待或生成 WAA proof（Camoufox 后端界面运行时到页面发出请求为止）的账户排在其余已就绪账户之后：会话粘性没有指定账户时，请求按策略先在没有 proof 排队的账户中选择，都在排队时再在全部有空槽位的账户中选择
- 附件总量超过 8 MiB 时，同组账户依次先选已授权 Drive、状态未知、没有 Drive 的账户
- 只能经 Drive 发送的附件只选 Drive 可用的账户，引用文件所属账户 Drive 不可用时同样换到 Drive 可用的账户，全都不可用时直接返回需要 Drive 的错误。这类附件为：
  - 总量超过 200 MiB 的附件
  - 在该账户上经 Interaction 接口发送而上游不接受内联的类型，如压缩包；`GENERATE_CONTENT_ACCOUNTS` 中改走 GenerateContent 的账户不在此列
- 账户的 Drive 授权状态写在账户目录的 `runtime-state.json`（`drive` 为 `granted` 或 `denied`），每次页面载入按 `GenerateAccessToken` 的结果更新（取得令牌为已授权，401 为未授权），附件上传成功或因缺少授权被拒时同样更新
- Drive 空间已满在 15 分钟内视为不可用，其间该账户上传成功时恢复
- 后台启动失败的账户 1 分钟内不再后台启动

上游通道：

- 生成请求的候选为账户与 `UPSTREAM_CHANNELS` 所启用通道的组合：Playground 按 `ListModels` 与权益判断，Build 按 Build 代理返回的 Gemini API 模型目录与相同权益判断
- 轮询的最近使用时间相同时，再按账户 ID 和候选通道顺序决定；粘性策略遵循 `ACCOUNT_ORDER`
- 冷却按通道记录（Build 为 `build:<模型>`）。只有自动路由且另一通道也合格时才可跨通道；`/v1` 固定 Playground，`/build/v1` 固定 Build。所有候选通道都冷却时按冷却规则排队或返回 429
- `-build` 模型只使用 Build 写代码助手通道 `assistant`，冷却 scope 为 `-build` 模型 ID，同一账户同时只运行一个 `-build` 生成，对话续接得上某账户应用中的 trajectory 时该账户优先；通道规格见 [Build 通道](build.md)
- 计数、Live、转录与 Drive 文件引用使用 Playground RPC

并发与 Cookie：

- 并发槽位、Worker 与 WAA 按账户共享
- 每个账号最多同时租用 `PER_ACCOUNT_CONCURRENCY` 个请求槽位；首个请求获取跨进程文件锁，最后一个请求释放
- 同一账户同时进行的请求各用一个页面
- 请求发完后，轮询的可用账户（`fill-first` 为该请求的账户）都没有空闲页面时，后台为该账户再开一页留给下一个请求
- SpiderMonkey 每账户至多 `PER_ACCOUNT_CONCURRENCY` 加 1 页，Camoufox 至多 `PER_ACCOUNT_CONCURRENCY` 个标签页且不少于 2 个
- 多开的页面空闲 30 分钟后关闭，Camoufox 为 5 分钟；只有一个启用账户时，SpiderMonkey 就绪后即开好第二页并一直保留
- WAA proof 由账号 worker 串行生成，`GenerateContent` 由同一 Camoufox Worker 的页面并发发送并流式读取（`WAA_BACKEND=spidermonkey` 时由账户 runtime 的 Go HTTP 发送）
- 请求前使用 Worker 当前 Cookie 生成 Authorization，响应头到达后把 Worker Cookie 原子同步到账户持久状态；其他 MakerSuite HTTP 响应的 Cookie 在响应头到达时与最新账户状态合并

换号与重放：

- 未固定账户的请求遇到可重试错误时，可以在首个上游语义事件前切换到尚未尝试且有资格的账户。非额度错误计入 `MAX_ACCOUNT_SWITCHES`，额度用尽单独计入 `MAX_QUOTA_SWITCHES`，登录失效不占这两项预算。换号仍受请求原有的账户与通道范围约束
- 上游 503 的换号预算由 `MAX_HIGH_DEMAND_SWITCHES` 决定：默认 `shared` 与非额度错误共用次数，正整数单独计数，`0` 直接返回 503
- 上游对生成请求返回 404、协议错误码 5（WAA 运行态与续接上游 interaction 的 404 除外）时，同时重新载入该账户与其余启用、空闲、仍列出该模型且本次请求还没试过的账户的页面刷新目录，正忙与已试过的账户在后台刷新，停用与需要重新登录的账户不刷新；同一账户已有重新载入在进行时等它完成。任一账户刷新后仍列出该模型、或有正忙的可用账户仍列出它时照常换号，空闲账户刷新后都不再列出时以模型不存在结束
- 上游以 403、协议错误码 7 拒绝账户（官网不跳转拒绝页的情形）时，自上次成功后第一次被拒只换号；没有其他账户可换时在该账户上重试一次；连续第二次被拒起，该账户在该模型上冷却 1、5、15、30、60 分钟，成功一次后重新计数
- `WAA_BACKEND=spidermonkey` 时，生成请求在收到响应头前连接断开的处理：
  - 等待响应头不到 5 秒时在原账户重放一次，不计入 `MAX_ACCOUNT_SWITCHES`
  - 等满 5 秒后断开的换号并计入，没有其他账户可换时在原账户上重试一次
- `WAA_BACKEND=spidermonkey` 时，本机网络变化或电脑睡眠醒来后，之后的请求新建上游连接；此时正在等响应头的请求若所用连接已断开，约 10 秒内按上一条重放
- Drive 引用随需要临时复制到生成账户，显式账户和视频任务保持账户绑定
- Chrome 导入状态保留续签材料，HTTP `401` 时在同一固定出口续签一次、重建该账户 WAA runtime 并重放请求

Worker 容量由热池目标、活动上限和单账户并发共同约束。

启动与替换：

- 活动数低于 `MAX_ACTIVE_WORKERS` 时直接启动并发布新 Worker
- 容量已满且存在空闲旧实例时，先关闭选中的旧实例并释放槽位，再启动替代 Worker；不能为了替换临时突破 `MAX_ACTIVE_WORKERS`
- 被替换的空闲实例按以下顺序选择：对请求模型处于冷却（全局或该模型限额）的实例优先，同类中最久未用者优先；其次为最久未用实例
- 每次替换独占其选中的旧实例，其他仍在处理请求的 Worker 不受影响。启动并发仍受 `WARM_STARTUP_CONCURRENCY` 限制
- 关闭失败的 Worker 或租约占用原槽位，后续 Stop 重试清理；不会把关闭失败视为已经释放容量

排队：

- 请求只在取得容量槽位时占用冷账户；没有可立即使用的槽位时释放该账户并重新分类，由任一空闲的热 Worker 或新释放的槽位接收
- 存在可调度账户但暂时没有空闲槽位的请求按相同选择条件排队，在租约释放或 Worker 状态变化时唤醒，直到请求超时：
  - 可用账户先按 API key 绑定、指定账户与模型绑定收窄
  - 与前面等待中的请求共用的账户先到先服务，前面的请求用不到的账户直接使用
  - 前面的请求只占着它此刻能用的账户，即空闲、被占用、正在启动，或它在等冷却恢复的账户；因限额、账户状态、权益、搜索额度或 Drive 等原因接不了它的不算
- 候选账户全部处于冷却时，最早恢复时间在 1 分钟内且不晚于请求期限的请求排队等待恢复，更晚的请求直接返回 429，错误信息给出最早恢复时间
- 本次请求自己撞限的账户等同于已经试过，不排队等它恢复；没有其他账户可用时立即返回 429 与其中最早恢复的时间
  - 同时生成多个回答时各路共用这份记录（`GenerateRequest.QuotaHits`），一路撞限的账户其余各路也不等
  - 已经输出正文的回答在续写轮换账户时仍排队等待
- 有 Worker 的账户在某模型上进入超过 1 分钟的冷却时，若活动与启动中的 Worker 少于 `MAX_ACTIVE_WORKERS`，后台为一个对该模型未冷却、还没有 Worker 的候选账户启动 Worker，冷却账户的 Worker 保留

回收与容量设置：

- 正数热池中超出 `WARM_WORKER_LIMIT` 的 Worker 空闲 5 分钟后关闭；默认零热池的空闲回收时间约为 30 秒
- 管理端保存容量设置后立即作用于当前生成服务：Worker 数超过新的 `MAX_ACTIVE_WORKERS` 时立即关闭多出的空闲 Worker，忙碌的在请求结束后的回收检查中关闭；热池少于新的 `WARM_WORKER_LIMIT` 时补足预热；等待中的启动与请求按新的 `WARM_STARTUP_CONCURRENCY` 与 `PER_ACCOUNT_CONCURRENCY` 放行

账户的 WAA runtime 租约由其他进程持有时：

- 该账户退出预热与调度候选，首次 5 秒后重新探测，每次仍被占用时间隔翻倍、上限 1 分钟，每段占用只记录一条日志
- 指定该账户或只剩该类账户的请求返回账户正在使用的错误

`FIRST_EVENT_HEDGE` 不为 `off` 时，`FIRST_EVENT_HEDGE_MODELS` 列出的模型（留空时为目录能力含 `output_continuation` 的模型）的生成请求，原请求从取得账户起等待首个语义事件达到阈值后，为该请求发起一个备用请求。

阈值：

- 自定义秒数为固定阈值
- `auto` 取该模型与通道近 24 小时最近 200 个原请求首字等待的 p95，样本少于 20 个时不发起
- 原请求的样本为取得账户到首事件的时长，被备用请求取代的原请求按已等时长计入，备用请求不计入；管理进程启动时从请求账本补入近 24 小时的样本

备用请求的账户：

- 先用 Worker 已就绪且没有活动请求的其他账户，没有时用原账户的其余并发槽位
- 引用已上传文件或指定账户的请求只用原账户的其余并发槽位
- 用原账户时，原请求在等响应头的内联附件重新上传，不引用同一个文件
- 都没有时每秒复查；同时进行的备用请求最多 4 个
- 后台 Responses 与 Interaction、Deep Research 与 Antigravity 等 agent（`interaction_agent`）与 `-build` 写代码助手请求不发起备用请求

结果：

- 先出首事件的一方继续，另一方取消上游请求、清理临时文件并释放租约
- 备用请求失败时原请求继续等待；原请求先以可重试的错误失败时，备用请求随后被上游拒绝不结束整个请求，照常换号重试；两者的失败都计入换号次数，用完时结束
- 被取消的请求同样计入上游的每日与每分钟请求额度
- 账本的 `attempts` 以 `hedge` 标记备用请求，以 `superseded` 标记被取代的一方

`FIRST_EVENT_TIMEOUT` 不为 `off` 时，除后台 Responses、后台 Interactions 与 agent（`interaction_agent`）外，每次生成尝试（含 `-build` 写代码助手）从取得账户起等待首个语义事件达到阈值后，取消该尝试并换号：

- 计入 `MAX_ACCOUNT_SWITCHES`，不冷却账户、不改账户状态、不重建 Worker；没有可换账户或换号用尽时返回 504 并写明 `FIRST_EVENT_TIMEOUT`
- 与 `FIRST_EVENT_HEDGE` 同开时原请求与备用请求各自计时，一方到期取消不影响另一方继续等待；`REQUEST_TIMEOUT` 管整个请求，更早到期时直接结束请求不换号

同一模型与通道最近两个请求都在本请求开始前 30 秒内以连接断开失败、其间没有请求收到首个事件时，本请求在前两个账户上的尝试也都以连接断开失败就以原错误结束。

故障重置先等待同账户的活动请求释放租约；等待期间该账户暂停接收新请求。客户端取消只结束自身生成请求；账户后台任务需显式 DELETE。页面与 WAA 初始化就绪后才发布 Worker，不再提交 Hello 预热生成；业务请求发送前再次检查账户冷却状态。

非流式请求在提交结果前收齐上游事件，首事件之后的传输中断也可丢弃部分结果并换号；普通协议或参数错误不因此重试，流式响应在首事件后不重放。清理中断流时仍监听请求取消，避免一直占用账户槽位。公开 `/v1` 固定 Playground，`/build/v1` 固定 Build；后者按目录中的 `assistant_route` 将 `-build` 模型送入独立写代码助手，而普通模型仍走旧 Build 代理。换号、额度冷却与非流式优先选项均不能越过 URL 指定的通道，未固定通道的内部调用和 `/v1beta` 才保留原组合调度。

额度冷却按 `quota_unit`、`quota_limit`、`quota_metric`、错误文案依次判定周期。明确的每日限额在美国太平洋时间次日零点恢复；分钟限额按有效的 `window_start_time` 恢复；通用 429 按同一账户同一 scope 的连续次数冷却 1、5、15、30、60 分钟，成功后从 1 分钟重新开始，同范围已有更晚恢复的冷却时保留它。没有明确恢复时间的 `reached your usage limit` 或 Build 助手每用户套餐限额也在同一 scope 按该档位递增；套餐限额的活跃冷却不因并发失败而延长，过期后再次失败才升档。`RetryInfo` 与 `Retry-After` 提供的重试时间优先。所有额度项均为 `limit: 0` 时标为无配额，仍遵守明确的周期或重试时间。全局范围由额度元数据确认，其余错误只冷却失败模型或能力 scope；正文后的额度错误与 Live 会话错误使用同一规则。冷却日志只记录实际生效的期限，陈旧代际或检查时间不覆盖新状态。HTTP 错误响应按可重试时刻返回 `Retry-After`，Gemini 同时返回 `RetryInfo`。

- 分钟窗口已结束而上游仍按它拒绝时冷却 10 秒
- 写明恢复时间的套餐限额形如 `You've reached your usage limit for this model (resets in 10 hours, 2 minutes)`；没有重试时间的套餐限额为 `You've reached your usage limit`，或 Build 写代码助手步骤带每用户额度标记
- 按连续次数冷却的错误按同一账户同一 scope 计数，该 scope 成功一次后从 1 分钟重新开始；没有重试时间的套餐限额在冷却未结束时的并发失败沿用当前期限
- `RetryInfo` 与 `Retry-After` 提供的重试时间优先；同范围已有更晚恢复的冷却时保留它
- 错误列出的额度项上限全部为 0（`limit: 0`）时冷却类型为无配额，期限同样按上述规则
- 全局范围由额度元数据确认，其余错误只冷却失败模型或能力 scope；正文后的额度错误与 Live 会话错误使用同一规则
- 订阅模型遇到额度错误或收到不带周期、重试时间与限额详情的 429 时，后台刷新该账户的权益与目录，同一账户每分钟最多一次；档位变化时清除该账户的短期限额冷却
- 管理端可手动清除某一 scope 的冷却；每日恢复仍按美国太平洋时间计算

全部候选账户都在冷却，且本请求累计排队已到 1 分钟、最早恢复晚于剩余时长或最早恢复的是权限拒绝冷却时，套餐限额、每日限额与权限拒绝冷却中的账户仍接收请求。上游按每个请求判定是否放行：额度用尽后较短的请求仍可能完成，权限拒绝也是间歇出现。

此回退仍受 URL 固定通道、API key 与模型账户绑定约束；累计排队使用本请求的冷却排队预算，不因重试重置。

- 同一请求依次发往这些账户、每个账户一次，上游放行即完成
- 被拒的账户按上游原因更新冷却。套餐限额的恢复时间只精确到分钟，再次被拒算出的恢复时刻与已有冷却相差不到 1 分钟时，沿用已有的恢复时刻
- 全部拒绝时按最后一次的原因返回 429 或 503。429 的原因与恢复时间取自本次请求中撞限的账户里最早恢复的一个
- 套餐限额与每日限额冷却中的账户被拒后，服务记下这次请求的输入字节数（系统指令、各轮文本、函数参数与结果、内联附件），按它决定之后的请求是否再发给该账户：
  - 输入字节数不小于记录的请求跳过该账户，更小的请求照常发送
  - 几个账户都有记录时，先用字节数较大的账户
  - 记录 5 分钟后失效；失效后同一账户的同一模型再次被拒时重新记录，有效期依次为 15、30、60 分钟，成功一次后从 5 分钟重新开始
  - 有效期内再次被拒时，有效期不变，字节数取较小的一个
  - 被跳过的账户按冷却恢复时刻计入重试时间；冷却没有写明恢复时间、按次数递增时，取记录失效与冷却恢复中较早的时刻
- 冷却中的账户在这类发送中收到恢复更早的其他额度错误（如不带细节的 429）时，该错误另记为回退冷却，按连续次数 1、5、15、30、60 分钟递增，原冷却不变；回退冷却未结束的账户不再接收这类发送
- 没有可发的账户时直接返回 429 与最早恢复时间，不排队等拒绝记录失效

账户状态：

| 状态 | 含义 |
| --- | --- |
| `ready` | 认证有效且存在可调度容量 |
| `busy` | 账户存在独占操作、认证刷新或活动请求；调度仍按 `PER_ACCOUNT_CONCURRENCY` 判断剩余槽位 |
| `cooldown` | 账户的全局 `*` 冷却仍有效；模型 `scope`（状态记录范围）冷却只影响对应请求的候选分类 |
| `auth_required` | 账户级认证失败，需要重新登录或续签 |
| `restricted` | Google 拒绝账户使用 AI Studio（服务受限、年龄要求或 Workspace 停用），原因写入 `runtime-state.json`；启动、调度与巡检跳过，手动刷新读取成功后恢复；上游要求验证账户时，手动刷新另发一次生成请求，这次生成成功后恢复，其他结果保持受限并返回原因；账户状态改为就绪时直接清除受限记录，下一次请求仍被上游拒绝时重新标为受限 |
| `unavailable` | 当前运行时无法使用账户 |
| `disabled` | 账户配置已停用 |

认证结果携带 `authGeneration`（认证状态版本）与 `checkedAt`（检查时间），仅在账户对象、authGeneration 和时间顺序均匹配时应用；同一时间点的成功结果优先于失败。模型成功与冷却写回使用独立 `modelAccessGeneration`（模型状态版本）和 `checked_at`，目录变化时 modelAccessGeneration 递增，同一时间点已有 `verified` 时保留成功状态。

模型访问 scope：

| 操作 | scope | 成功与失败语义 |
| --- | --- | --- |
| 普通 GenerateContent | `<modelID>` | 规范 `EventFinish` 到达后写 `verified`；Code 7 保留已有记录 |
| CountTokens | `count-tokens:<modelID>` | 成功清该 scope 冷却，模型 `verified` 保持原值 |
| Transcribe | `<modelID>` | 非空文本或 segments 写 `verified`；Code 7 保留已有记录 |
| Live 纯文本 | `<modelID>` | setup 成功写 `verified`；每次 `SendText` 开始一次模型资格检查，`turn_complete` 更新成功 |
| Live 音频或图像 | `bidi-media:<modelID>` | `SendMedia` 开始一次模型资格检查并更新媒体 scope |
| Robotics | `bidi-media:<modelID>` | `SendText` 开始一次模型资格检查，`turn_complete` 更新成功 |

- `ModelAccessKey(scope, model)` 会移除 `models/` 前缀；空 scope 返回规范模型 ID，非空 scope 返回 `<scope>:<canonicalModelID>`
- Bidi setup 使用 lease（账户租约）时间，会话内每个 qualifying turn（一次模型资格检查）分配严格递增的 attempt 时间，`turn_complete` 消费对应 attempt
- 普通流式生成在规范 `EventFinish` 到达时写 `verified`；此前的 text、reasoning、tool、usage 和首事件用于输出与性能统计，终态前断流、取消或错误保持原验证状态

模型目录通过 `PageCatalogProvider.PageCatalog(ctx, accountID, reload)` 读取账户页面载入的 `GetLoggingContext`、`GetAiStudioBenefitTier` 与 `ListModels` 响应。有可复用 Worker 时读取当前目录，显式刷新可重载页面；新建临时页、冷启动与重载共用 `MAX_ACTIVE_WORKERS` 和 `WARM_STARTUP_CONCURRENCY`，满载时等待、重试或安全回收，不另开预算外页面。HTTP Cookie 导入只提交认证，不触发这条目录路径。

启动期同步：

- 对全部 enabled 且处于 ready、busy 或 cooldown 的账户执行；还没有目录的账户可并发排队读取，已有目录的账户按权益从高到低、同权益按账户 ID 逐个读取；每个账户占用一个普通并发槽位，并受 `MAX_ACTIVE_WORKERS` 与 `WARM_STARTUP_CONCURRENCY` 的页面预算约束
- 同步报错或返回空目录的账户进入 generation 内的 pending ID 集合
- 每个非空结果立即更新公共目录、账户状态，正数热池在 RUNNING 期间继续预热 Worker

运行期刷新：

- 启动期同步结束后，单个 30 秒 ticker（定时器）重新载入可用的 pending 账户的页面
- 同一循环从启动期同步开始时起每 24 小时按同样的顺序逐个重新载入全部 enabled 且处于 ready、busy 或 cooldown 的账户的页面；没有空闲槽位或正在冷却的账户在本轮最后等到槽位空闲再读，不能绕过页面预算；权益或目录变化时写回并发布账户与模型快照
- 冷却中的任务保留到期再试；需要登录、停用、不可用或已删除的账户退出重试，重新登录或启用后由账户更新流程重新同步
- 失败日志记录账户与原因，恢复成功记录模型数量

请求的模型不在任何账户的目录中时：

- 服务重新载入一个权益最高的账户的页面读取目录；同权益的账户中先选有空闲槽位的，都没有时等第一个空闲
- 请求等到该模型出现或这个账户读完再查找模型，仍没有时返回模型不存在；等待最长为 `REQUEST_TIMEOUT`
- 同一模型名 10 分钟内只这样读取一次，读完后的同名请求直接查找模型；1 分钟内已为其他模型名开始的读取直接共用
- 读到该模型或距上一轮巡检开始已满 10 分钟时，巡检在后台为其余账户读一轮，下一轮巡检从这一轮开始时计时

`modelRevision` 跟踪账户和配置变化，生成服务开始接收请求前会确认已应用当前 revision。

认证状态包含长期凭证和设备绑定材料，保存在本机受控目录。提交、Issue、CI 和普通日志使用脱敏材料，保留字段形状并替换 Cookie、token、proof、邮箱、账户 ID、提示词、响应正文和完整原始帧。

## 4. Go 协议层、公开端点与 Vue 管理端

公开端点统一读取同一份实时模型目录和规范事件：

| 协议 | 端点 |
| --- | --- |
| OpenAI Chat | `GET /v1/models`、`GET /v1/models/{model}`、`POST /v1/chat/completions` |
| OpenAI Responses | `POST /v1/responses`、`POST /v1/responses/input_tokens`、`POST /v1/responses/compact`、`GET/DELETE /v1/responses/{id}`、`GET /v1/responses/{id}/input_items`、`POST /v1/responses/{id}/cancel` |
| Gemini Interactions | `POST /v1beta/interactions`、`GET/DELETE /v1beta/interactions/{id}`、`POST /v1beta/interactions/{id}/cancel`，`/v1/interactions` 下路径相同 |
| OpenAI 与 Anthropic Files | `POST/GET /v1/files`、`GET/DELETE /v1/files/{file}`、`GET /v1/files/{file}/content` |
| OpenAI 媒体 | `POST /v1/images/generations`、`POST /v1/images/edits`、`POST /v1/audio/speech`、`POST/GET /v1/videos`、`GET/DELETE /v1/videos/{id}`、`GET /v1/videos/{id}/content` |
| OpenAI Transcribe | `POST /v1/audio/transcriptions`、`POST /v1/audio/translations` |
| OpenAI Embeddings | `POST /build/v1/embeddings`，固定 Playground 的 `/v1/embeddings` 不切换到 Build |
| Anthropic | `POST /v1/messages`、`POST /v1/messages/count_tokens` |
| Gemini | `GET /v1beta/models`、`GET /v1beta/models/{model}`、`POST /v1beta/models/{model}:generateContent`、`:streamGenerateContent`、`:countTokens`、`:embedContent`、`:batchEmbedContents`、`:predictLongRunning`、`GET /v1beta/operations/{id}` |
| Gemini Decision | `POST /v1beta/decisions`，调用目录方法 `createDecision` |
| Gemini Files | `POST /upload/v1beta/files`、`GET /v1beta/files`、`GET/DELETE /v1beta/files/{file}` |
| Realtime | `GET /v1/live`、`GET /v1/robotics/stream` |
| Gemini Live | `GET /ws/google.ai.generativelanguage.<版本>.GenerativeService.BidiGenerateContent` |

管理端路由：

| 能力 | 路由 |
| --- | --- |
| 健康与状态 | `GET /health`、`GET /api/status` |
| 模型与账户 | `GET /api/models`、`GET/POST /api/accounts`、`GET /api/accounts/exits`、`GET/POST /api/accounts/import/chrome`、`GET /api/accounts/import/browsers`、`POST /api/accounts/import/cookies/discover`、`POST /api/accounts/import/cookies`、`PUT/DELETE /api/accounts/{id}`、`PUT /api/accounts/{id}/state` |
| 账户任务 | `GET /api/accounts/tasks`、`DELETE /api/accounts/tasks/{id}` |
| 登录与刷新 | `POST /api/accounts/{id}/login`、`POST /api/accounts/{id}/refresh`、`POST /api/accounts/refresh`、`GET /api/login-view/{view}`（WebSocket） |
| 远程配对 | `GET /api/pairing`、`POST /api/pairing`、`POST /api/pairing/accounts`、`PUT /api/pairing/accounts/{account}/cookies` |
| 生成服务 | `POST /api/control/start`、`POST /api/control/stop` |
| Camoufox 准备 | `POST /api/camoufox/download`，后台下载或重试，进度由 `/api/status` 和 SSE `status` 返回 |
| 配置 | `GET /api/config`、`PUT /api/config`、`GET /api/paths?path=`（列出服务所在机器的目录与账户状态文件 `storage-state.json`，`path=roots` 列出文件系统根）、`POST /api/paths/pick?path=`（桌面版以系统对话框选择账户目录） |
| 冷却与请求 | `GET /api/cooldowns`、`GET /api/requests`、`POST /api/requests/{id}/cancel` |
| 用量与正文 | `GET /api/usage`、`GET /api/usage/pairs`、`GET /api/usage/records`、`GET /api/usage/records.csv`、`GET /api/requests/{id}/body` |
| 日志与事件 | `DELETE /api/logs`、`GET /api/events` |
| 在线更新 | `GET /api/update`、`POST /api/update` |

`/api` 接受 loopback 请求，并在请求带 `Origin` 时执行 same-origin 校验。`POST /api/pairing/accounts` 只校验配对令牌，`PUT /api/pairing/accounts/{account}/cookies` 只校验续签凭据。`/v1` 与 `/v1beta` 使用公开 API key 与 CORS。

OpenAI Responses 的 `previous_response_id` 与 Gemini Interactions 的 `previous_interaction_id` 共用最多 256 个响应节点，用于重建下一轮完整 contents；生成期间上一轮被淘汰时，新响应保存请求开始时读取的完整上下文。已保存的终态节点写入 `runtime/states.db`，保留范围内的 ID 在服务或进程重启后可查询与续接，未保存、已删除或淘汰的节点不可恢复。进行中的生成任务和账户任务不恢复；恢复的 `-build` 写代码助手按账户复用 Build 应用，并通过应用内对话轨迹继续会话，细节见 [Build 通道](build.md)。Drive、视频任务与产物文件的账户绑定写入 `runtime-state.json`，已完成产物可继续读取，但未完成视频不会因资源绑定持久化而继续执行。

- 已结束的节点写入 `runtime/states.db`；服务启动时读回节点 ID 与续接起点，节点正文在续接或查询时载入，重启前的 ID 仍可续接与查询
- 节点写入在释放节点表的锁之后在后台按顺序提交，响应不等提交完成，提交期间其他续接与查询照常进行；关闭时等排队的写入提交
- 对话库与续接状态库在服务就绪后交还空闲页，请求账本在后台清理过期记录后交还
- 旧 `states(seq,id,data)` 到 `nodes(seq,id,parent,data)` 的迁移在事务中保留 seq、ID 与 Data 原始字节并提取 ParentID；无效数据或冲突导致回滚。原生库就绪后的迁移测试仍是升级门禁，不以文档说明代替验证

请求账本（`runtime/requests.db`）：

- 表结构只维护 `internal/requestdb/requestdb.go` 中的一份 `schema`，不写按版本的 migration；打开数据库时由 `internal/sqlitedb` 与 `schema` 对齐：
  - 明细表 `requests` 与正文表 `request_bodies` 缺少的列按 `schema` 的列定义以 `ALTER TABLE ... ADD COLUMN` 补齐（新增列须带默认值）
  - 汇总表 `hours` 与 `days` 是可从 `requests` 重算的派生表，建表定义变化时删掉重建，随后从 `requests` 逐日重算；服务器本地时区变化导致 `days` 起点不对齐，或 `requests` 非空而汇总表为空时同样从 `requests` 重建
  - 索引定义变化时删掉重建；`schema` 中不再定义的表、索引、视图与触发器一并删除
- 明细与汇总的维度列只收请求发生时就确定、用于用量页筛选与分组的事实（当前为模型、账户、通道、协议、状态、API key 六个维度）；限额、预算、分组、用户这类业务状态不进入账本

新增上游能力从 `internal/aistudio` 开始：编码真实数组槽位、解码服务器事件，再由 `internal/api` 投影到公开协议。模型方法、上下文、输出上限、工具、声音、图片规格和视频规格均来自实时 `ListModels`。

`runtimeManager` 同时实现基础 `Service` 以及 Video、File、Bidi 和 Transcription 扩展接口。`internal/app` 负责资源账户绑定、跨账户文件复制、运行状态和重试流程；`internal/api` 负责 HTTP、SSE 与 WebSocket DTO，即公开协议使用的请求、响应和事件对象。完整请求字段、响应 DTO、SSE 和 WebSocket 事件见 [protocol.md](protocol.md)。

前端开发命令：

```powershell
cd web
npm run dev
npm run typecheck
npm run test
npm run lint
npm run format:check
npm run build
```

前端工具链为 Vite+：`vite.config.ts` 同时配置开发服务、构建、Oxlint 与 Oxfmt。

直接运行 `npm run dev` 时，API 代理默认指向 `http://127.0.0.1:2048`；可以通过进程环境变量 `AISTUDIO_DEV_API_TARGET` 修改。隔离开发实例使用 `12048` 时须显式设置该变量，详见 [Windows 开发服务器](#windows-开发服务器)。

- `npm run lint` 先运行 Oxlint，再运行 ESLint；ESLint 只负责 eslint-plugin-vue 的 `recommended` 模板规则，`<script lang="ts">` 由 `@typescript-eslint/parser` 解析，与 Oxlint 共有的规则由 eslint-plugin-oxlint 关闭，与格式化冲突的格式规则由 eslint-config-prettier 关闭
- `npm run typecheck` 由 vue-tsc 检查脚本与模板类型
- `npm run format:check` 由 Oxfmt 检查格式

Vite+ 将生产产物写入 `internal/webui/dist`，静态资源以 zstd 压缩后只保留 `.zst` 文件，`index.html` 与 woff2 字体保持原样；KaTeX 经 `web/src/playground/katex.scss` 只打包 woff2 字体。管理端通过本机 `/api` 路由管理生成服务、日志、账户、配置、模型冷却、活动请求和 SSE 状态事件；认证状态与 WAA 对象只保存在服务端。

管理端提供简体中文、繁體中文、English、日本語、한국어、Français 与 Deutsch：

- 所选语言保存在浏览器的 `user_lang`，未选择时按浏览器首选语言选择，都不支持时为 English
- 文案位于 `web/src/locales/<语言>.ts`，`zh-CN.ts` 定义全部键，其他语言按同一键集合提供 `messages`，缺键时类型检查失败
- 每种语言打包为单独的文件，页面只加载当前语言与切换到的语言
- 管理接口错误体的 `error.code` 对应 `error.<code>` 文案，`{detail}` 填入服务返回的 `error.message`，未收录的错误码显示服务原文

服务生成的日志、错误、账户状态、冷却原因与命令行输出以简体中文写成，`internal/i18n/messages/<语言>.json` 是其他六种语言的翻译表：

- 键为源码中含中文的字符串字面量与 Go 格式串，值为译文，`{0}`、`{1}` 依次对应格式动词
- 新增或修改含中文的文案时，在六个翻译表中写入同一键的译文
- 上游原文、账户、模型名与数值保持原样

`internal/i18n` 与 `web/src/messages.ts` 按同一规则翻译：

1. 整句匹配格式串，格式串开头的格式动词取最长匹配，格式动词的取值递归翻译
2. 整句没有匹配时，依次按换行、` | `、`; `、`；` 分段
3. 按第一个 `: ` 或 `：` 拆成外层说明与内层原因
4. 按不含格式动词的文案前缀拆开
5. 最后拆开 `键=值`

输出语言：

- 管理端按界面语言显示服务文案，翻译表由 `GET /api/i18n/{locale}` 返回，简体中文不需要翻译表
- 控制台与命令行按操作系统语言输出，日志文件保持简体中文

`internal/webui/embed.go` 使用 `//go:embed dist`，Go 构建前必须生成当前前端产物。管理端的静态文件与 `/api` 响应：

- 预压缩的 `.zst` 静态文件按 `Accept-Encoding` 返回：接受 zstd 的客户端直接收到 `.zst` 内容；接受 gzip 而不接受 zstd 的客户端收到由解压原文首次压出并缓存在内存的 gzip 内容；其余客户端收到解压后的原文；响应带对应的 `Content-Encoding` 与 `Vary: Accept-Encoding`
- `/assets/` 下文件名带内容哈希的静态文件带 `Cache-Control: public, max-age=31536000, immutable`；其余页面与静态文件带 `Cache-Control: no-cache` 与 ETag（随编码变化的资源为弱 ETag，其余为强 ETag），`If-None-Match` 命中时返回 304
- 入口页的内联脚本在资源载入失败、入口模块解析失败或 `vite:preloadError` 时，以 `cache: reload` 重新取回本页的 `/assets/` 资源后重载，30 秒内只重试一次
- `/api` 的 JSON、CSV 与事件流响应同样以 gzip 返回给接受 gzip 的客户端，事件流每个事件写出后随即刷新
- 管理端从 `/api/events` 接收 `status`、`models`、`accounts`、`account_tasks`、`log`、`cooldowns` 和 `request` 事件

API 试用页位于 `web/src/playground/`，路由与官网相同（`/prompts/new_chat`、`/prompts/new_image`、`/prompts/new_video`、`/generate-speech`、`/new_music`、`/live`、`/prompts/:id`）。

请求与显示：

- `request.ts` 由对话轮次与运行设置组成 Gemini `generateContent` 请求
- `protocols.ts` 把同一请求转换为 OpenAI Chat、OpenAI Responses、Anthropic Messages 或 OpenAI Images，并以 `eventsource-parser` 读取各协议的 SSE，以各协议完成事件结束请求；流内错误与提前断流显示为失败
- 服务端的响应头、正文和心跳的刷新错误沿 HTTP 写入路径返回，事件转发在取消时释放账户租约
- 停止后可继续提交；运行快捷键在 User settings 中选择 Ctrl + Enter（默认）或 Enter
- 删除一轮或从较早的一轮重新运行时，被移除的轮次可以在提示中撤销
- 重新运行的回答没有生成完（失败、断网或点了停止）时，撤销提示保留到用户处理，对话库中仍是重新运行之前的对话，刷新页面、切换对话或关闭对比模式的左侧后回到那时的内容；继续发送或关闭提示后以当前的对话为准
- 生成的图片按 `upscale.ts` 列出可选的 2K、4K、8K 档位，提高分辨率的请求只含原图一轮，它与结果不进入后续请求的上下文
- 回复正文由 `markdown-it` 按 Markdown 渲染，原始 HTML 按文本显示

对话保存：

- 对话保存在 `runtime/prompts.db`，经 `/api/prompts` 读写，在轮次、标题或运行设置变化后合并保存
- 历史页的重命名经 `PATCH /api/prompts/{id}` 只改写标题与描述，复制经 `POST /api/prompts/{id}/copy` 在服务端完成
- 附件与生成的媒体按内容的 SHA-256 存为 `runtime/prompt-media/<ID>`，对话中只记 `mediaId`；`GET /api/prompts/media/{id}` 返回原文件，加 `?thumbnail` 返回短边不超过 480 像素的 WebP
- `/library/images` 列出 `GET /api/prompts/media` 返回的全部生成图片，同一张图片只列一次
- `DELETE /api/prompts/media/{id}` 把各对话模型轮次中的这张图片换成 `deletedMedia` 标记，显示为“图片已删除”，不再发给上游；用户附件中的同一张图片与文件保留
- 与官网一样，标题经 `POST /api/prompts/title`（`GenerateTitle`）生成：对话页在未命名时于运行结束后以最后一轮用户文本与模型回答生成，视频、音乐与 Imagen 页在提交时以提示词生成；失败时保持 Untitled prompt

运行设置按模型目录的能力字段显示，只发送界面上可见且已填写的参数，未填写的数值参数由模型默认值决定；所选协议无法表达的设置（`protocols.ts` 的 `protocolSupports`）在该协议下隐藏。

图片、视频、语音、音乐与实时对话页位于 `media/`，宽高比、分辨率与时长取自模型目录的 `capability_options`：

| 页面 | 端点 |
| --- | --- |
| 图片 | Gemini `generateContent` 或 OpenAI Images |
| 视频 | Gemini `predictLongRunning` 或 OpenAI Videos |
| 语音 | `/v1/audio/speech` 或 Gemini 端点 |
| 音乐 | Gemini `generateContent` |
| 实时对话 | `/v1/live` WebSocket |

语音页与官网一致边生成边播放：两种协议都以 SSE 取得 24 kHz PCM，每收到一段就接着播放，全部收完后封装为 WAV 供下载；单段试听收完后播放。

音乐页在地址没有指定模型时使用目录中第一个音乐模型。模型接受音频输入时，文字视图中生成的歌可以接着修改：上一首的模型轮连同 `thoughtSignature` 放在新描述之前；移除这首歌后生成新歌。

日志页保留最近 10000 条事件，按请求与运行阶段合并后先显示最近 200 行。关闭自动滚动时，当前首行保持固定，新日志追加在末尾。请求详情与阶段步骤在首次展开时渲染。

管理面板默认打开日志页，不是账户页；侧栏折叠与账户地区不预填保持现有行为。抗截断 normal view 只在公开响应和用量展示层隐藏保留前缀，不修改实际目录与审计请求名。`requested_model` 保留原始请求，`response_model` 记录响应模型；用量展示只移除一次 `抗截断-`，保留 `models/` 与模型后缀。工具调用数来自实际观察到的内部传输工具和普通函数调用，不按抗截断开关固定填 1，内部工具名和统计字段不泄漏到生成响应，详见 [协议规范](protocol.md#抗截断与普通响应视图) 与 [用量账本](logging.md#用量账本)。

“接入”页由 `web/src/access/` 提供客户端配置、按实时模型能力生成的 SDK/cURL 示例与端点表，复用试用页的协议转换及固定 URL 选择。目录中的 Build-only 和 `assistant_route` 写代码助手模型使用 `/build/v1`，不能因新接入页统一写死 `/v1`；通道按真实目录判断，而不是仅凭 `-build` 名称后缀。Agent 页按目录的 Agents 分类和 Interaction 配置显示 Deep Research / Antigravity 的工具及模型设置；后台任务标记 `interaction_task` 本身不能区分 Agent 与普通模型。支持范围取决于所选 Agent 和公开协议，不承诺所有客户端工具都由服务器执行。

## 5. 协议实现

新增上游能力按以下顺序实现：

1. 在 `internal/aistudio` 定义规范请求、响应类型与模型能力
2. 编码 [protocol.md](protocol.md) 中对应的 JSON+protobuf 数组
3. 将网络增量解码为规范事件
4. 由 `internal/api` 分别投影 OpenAI、Responses、Anthropic 和 Gemini 协议，响应的块、字段与顺序与各协议官方服务的输出一致
5. 将结构化状态与操作入口绑定到管理端

`internal/api` 消费规范请求与事件，`internal/aistudio` 管理账户文件、WAA runtime、原始上游数组和实时模型能力。资源型操作在创建时记录账户 ID，后续轮询、下载与提示引用使用该账户。

已识别字段校验类型和 oneof 约束。未知非空槽保留为 provider 事件或原始扩展字段；无法解释的已消费字段和无效媒体内容返回结构化协议错误；缺失完成帧报告为上游流中断。

## 6. 构建与贡献

本地数据库使用经 cgo 编译的 SQLite，`internal/waa` 经 cgo 链接 SpiderMonkey 静态库，`internal/imagecodec/libwebp` 经 cgo 链接 libwebp 静态库。构建需要 C/C++ 编译器与当前平台的静态库：

| 平台 | C/C++ 编译器 |
| --- | --- |
| Windows | llvm-mingw 的 UCRT 版 clang |
| macOS | Xcode Command Line Tools |
| Linux 命令行版 | Zig |
| Linux 桌面版 | gcc |

静态库分别来自 [Mag1cFall/firefox](https://github.com/Mag1cFall/firefox/releases) 与 [Mag1cFall/libwebp](https://github.com/Mag1cFall/libwebp/releases) 的 Releases，下载与 `CC`、`CXX`、`CGO_CPPFLAGS`、`CGO_LDFLAGS` 的设置见 README 的源码构建一节。发布二进制前先构建前端：

```powershell
cd web
npm ci
npm run build
cd ..
go build -trimpath -o aistudio2api.exe ./cmd/aistudio2api
```

提交前执行与修改相关的功能验收、前端检查及 Go 静态检查：

```powershell
go vet ./...
```

桌面版以构建标签 `desktop` 编译，`internal/desktop` 用 Wails v3 创建窗口与系统托盘，发布构建同时加 `production` 标签。Linux 桌面版另加构建标签 `gtk3`，需要 `libgtk-3-dev` 与 `libwebkit2gtk-4.1-dev`，链接 glibc 版静态库 `linux-amd64-gnu`：

```powershell
go build -trimpath -tags desktop,production -ldflags "-H windowsgui" -o aistudio2api.exe ./cmd/aistudio2api
```

```bash
CGO_ENABLED=1 go build -trimpath -tags desktop,production,gtk3 -o aistudio2api ./cmd/aistudio2api
```

上面的 Bash 命令用于 Linux，macOS 不加 `gtk3`。Linux 的主窗口与托盘菜单把 WebKitGTK 的硬件加速策略设为 `WebviewGpuPolicyNever`，页面由 CPU 绘制，不经 GL 合成。Linux 启动时检查会话总线的 `org.kde.StatusNotifierWatcher`；没有托盘宿主（例如未安装托盘扩展的 GNOME）时关闭窗口即退出，宿主之后出现时再创建托盘。

Linux AppImage 由 `build/linux/appimage.sh` 在 Ubuntu 22.04 上以 `linuxdeploy` 收集依赖、用 `mksquashfs` 打包，随包带上 WebKitGTK、GTK 与 GLib，以及构建机的 GIO 模块（TLS、代理与设置）和 GTK 输入法模块（含 ibus 与 fcitx5）；AppRun 以 `GIO_MODULE_DIR` 与 `GTK_IM_MODULE_FILE` 让程序只加载这些随包模块。

Windows 桌面版启动时经 Wails 查询 WebView2 运行时版本。查不到且以显示窗口方式启动时，用消息框询问是否安装，询问的同时在后台下载微软 Evergreen 引导程序：

- 确定后等下载完成，后台下载失败时重新下载一次，以 `/install` 按当前用户权限安装；下载与安装进度显示在引导程序自己的窗口中，完成后创建桌面窗口
- 询问与安装期间管理服务照常启动，双击托盘图标或再次运行可执行文件在默认浏览器打开管理页面
- 取消询问时删除已下载的引导程序；在引导程序窗口中取消安装与取消询问相同；安装失败时先以消息框说明
- 取消、安装失败或以隐藏方式启动时只创建托盘：服务就绪后在默认浏览器打开管理页面，双击托盘图标或再次运行可执行文件也打开管理页面

Windows 桌面版的 WebView2 数据写入 `%LocalAppData%\AIStudio2API\WebView2`。

有托盘时，主窗口在显示时创建，关闭时连同 WebView 一起销毁，进程保留托盘；再次运行或从托盘显示窗口时，以上次的位置、大小与最大化状态重建并打开上次管理路由。页面经 `busy:1`、`busy:0` 告知桌面壳是否需要保留：有生成或管理写请求、待保存或保存失败的对话、未发送输入、未保存设置，或只在页面内的生成图片与音频时，关闭只隐藏窗口，空闲后再销毁。Linux 无托盘宿主时采用退出行为，不依赖不可见的托盘入口。托盘菜单在页面加载前按系统语言显示，之后跟随界面语言。

隐藏但尚未销毁期间，从托盘显示窗口取回原页面；按 Alt 或 F10 不进入隐藏窗口的菜单。

Windows 与 Linux 的主窗口无边框，标题栏由页面绘制。Windows 上 WebView2 以合成托管方式运行，标题栏与最小化、最大化、关闭按钮作为非客户区参与系统命中测试：悬停最大化按钮时显示贴靠布局，右键标题栏打开系统菜单，双击标题栏最大化或还原。

托盘与菜单栏菜单：

- Windows 托盘菜单是 `tray_windows.go` 以 Win32 GDI 绘制的弹出窗口：
  - 右键或用键盘打开托盘图标菜单时，以 `Shell_NotifyIconGetRect` 取得的图标位置为排除区域贴着图标弹出，并限制在所在显示器的工作区内
  - 配色与管理页面下拉框相同，页面经 `theme:dark`、`theme:light` 消息告知界面主题，页面加载前跟随系统深浅色
  - 字号与间距按所在显示器的 DPI 缩放
  - 方向键、Home、End 移动高亮，回车与空格选择，Esc 或失去焦点时关闭
- Linux 通过 Wails 小窗口渲染 `tray.html`，使用与 Windows 相同的菜单配色、行高和键盘操作，关闭菜单时销毁窗口；StatusNotifierItem 的 `Activate` 事件（单击）显示主窗口，`ContextMenu` 事件打开自绘菜单
- macOS 菜单栏图标使用系统菜单，单击或右键时由系统弹出；应用菜单为应用、文件、编辑、显示与窗口五个系统标准菜单。两个菜单的文字跟随界面语言，用词取自同语言 macOS 的系统菜单；页面加载前按 macOS 首选语言显示

Windows 与 Linux 托盘菜单的“开机自启动”每次打开菜单时从系统读取勾选状态，macOS 菜单栏菜单的“登录时打开”在设置菜单与每次切换后读取；设置失败时以对话框显示错误：

- Windows：写入 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` 的 `AIStudio2API` 值，命令为带引号的当前可执行文件加 `-open-ui=false`；值指向其他可执行文件或被任务管理器在 `Explorer\StartupApproved\Run` 中停用时显示为关闭，开关时删除 `StartupApproved\Run` 中的记录
- Linux：写入 `~/.config/autostart/aistudio2api.desktop`，`Exec` 为当前可执行文件（从 AppImage 运行时为 AppImage 文件）加 `-open-ui=false`；指向其他程序或含 `Hidden=true`、`X-GNOME-Autostart-enabled=false` 时显示为关闭
- macOS：经 Wails 注册登录项，macOS 13 及以上从 `.app` 运行时使用 SMAppService，登录后打开窗口；其余情况写入带 `-open-ui=false` 的 LaunchAgent

应用图标与打包配置在 `build/`：

- `appicon.svg` 为图标源文件，`appicon.png` 与 `windows/icon.ico` 由 `wails3 generate icons` 从它生成
- `darwin/appicon.svg` 是按 macOS 图标网格缩到 824/1024 并带投影的同一图标；`darwin/icons.icns` 由它渲染的 1024 像素 PNG 经 `wails3 generate icons` 生成；同一 PNG 缩到 512 像素为 `internal/desktop/icons/appicon-mac.png`，macOS 桌面版启动时设为 Dock 与对话框图标
- `darwin/*.lproj/InfoPlist.strings` 为各语言的麦克风与摄像头使用说明，打包时与 `icons.icns` 一起放入 `.app` 的 `Contents/Resources/`，系统对话框与菜单随之按系统语言显示
- `cmd/aistudio2api/rsrc_windows_amd64.syso` 包含 Windows 图标、清单与版本信息，`go build` 构建 Windows amd64 时自动嵌入。CI 用 llvm-mingw 的 `windres` 生成该文件；非标签构建使用版本号 `0.0.0`：

```bash
bash build/windows/syso.sh 0.0.0 cmd/aistudio2api/rsrc_windows_amd64.syso
```

默认 SpiderMonkey 运行不准备 Camoufox，显式浏览器登录或浏览器 Cookie 验证时才按需准备；HTTP Cookie 验证不启动浏览器。`WAA_BACKEND=camoufox` 时在管理服务启动后于后台下载，生成服务等准备完成后就绪，管理页面显示下载/解压进度与可重试的错误。贡献内容聚焦单一功能或协议变更，并使用脱敏后的请求与响应样例。

GitHub Actions 的 `build.yml` 在推送 `main`、推送 `v*` 标签、Pull Request 和手动触发时均调用一次 `checks.yml`，后者仅接受 `workflow_call`。前端在 Node.js 24.15.0/npm 11 上执行类型检查、测试、lint、格式检查与生产构建，只上传一份 `frontend` 供各平台打包复用。Go 使用 `go.mod` 指定的版本：在 Linux 上运行 vet 和单元测试，并针对 Windows amd64 交叉执行 `go vet -tags desktop,production`，不运行 Windows 单元测试。检查通过后才并行打包；Pull Request 与手动运行不发布 Release 或镜像。

Linux、Windows 与 macOS 构建任务经 `.github/actions/static-libraries` 下载对应目标的 SpiderMonkey 与 libwebp 静态库。Go 模块与编译缓存按任务、架构和工具链在 `main` 上保存，标签与 Pull Request 恢复缓存，SQLite、SpiderMonkey 与 libwebp 的 CGO 编译产物随 Go 编译缓存复用。

- `internal/chromeauth/native/abe_helper_amd64.bin` 是 Windows Chrome 导入用于解密 App-Bound 主密钥的无导出 x64 DLL，使用上文的 llvm-mingw UCRT 版 clang 从 `abe_helper.c` 编译，只链接 Windows 系统库与系统 UCRT：

```bash
x86_64-w64-mingw32-clang -shared -O2 -s -o internal/chromeauth/native/abe_helper_amd64.bin internal/chromeauth/native/abe_helper.c -lole32 -loleaut32 -lcrypt32
```

实现与评审按以下设计原则取舍：

- 全兼容：公开协议接受各协议标准的全部有效输入；上游或某个标准拒绝的输入，在适配与编码层改写成上游接受的形式
- fail fast：出错时在出错处以真实原因失败，错误让客户端能按自己的策略重试；找不到合理解释的输入在发送前返回说明原因的错误
- 默认行为先保证请求可用，其次照上游原样；上游的额度、权限与模型状态按上游返回处理
- 接口与官方 API 用法一致：同样的请求发给官方 API，模型看到的上下文相同
- 主路径只包含必需的步骤：可有可无的步骤删除，必需而耗时的步骤（下载、目录同步、预热）在后台或按需进行
- 请求、身份、节奏与界面行为对齐官网；官网能完成而服务失败属于服务缺陷
- 修复沿报错路径修根因，同类字段、嵌套结构与其他协议入口一起修
- 代码只处理真实会发生的情况，选能满足需求的最简单实现
- 模型、方法与能力以账户的实时目录为准

贡献内容聚焦单一功能或协议变更，并使用脱敏后的请求与响应样例。

发布包使用 `go.mod` 指定的 Go 版本构建。仅当仓库变量 `BUILD_MACOS=true` 时生成 macOS 桌面和命令行包；跳过 macOS 不阻塞其他平台发布。

- `checks.yml` 对 Pull Request 与 `main` 推送执行前端类型检查、lint、格式检查与构建，以及 Go 单元测试与 vet
- `build.yml` 在 `v*` 标签的推送上并行构建 Linux 两个架构与安卓 arm64 的命令行版、Windows 版与各桌面版；Pull Request 与手动构建只生成 artifact，不操作 Release 或等待发布
  - 各任务把发布包与在线更新包直接上传到该版本的 Release
  - 全部上传完且同一提交的 `checks.yml` 通过后公开 Release，再推送 Docker 镜像
- 每个平台的任务在打包的同时由 `build/delta/target.sh` 从最近三个正式版本的发行包生成二进制差分，`release` 任务合并各平台的清单为 `update-manifest.json`
  - 差分在“与旧文件某处相减”和“照抄新内容”之间按估计的压缩后大小选取
  - 整体平移的地址表按条目之间的差找到旧文件中的对应位置
- 前端产物由单独的构建任务产出并在各 Go 任务间共享；各任务经 `.github/actions/static-libraries` 下载对应目标的 SpiderMonkey 与 libwebp 静态库
- Go 模块与编译缓存的键由检查项、Go 版本与 `go.sum` 哈希组成，恢复时取最近的缓存
  - 只有 `checks.yml` 在 `main` 上运行时写缓存，标签与 Pull Request 恢复 `main` 的缓存
  - SQLite、SpiderMonkey 与 libwebp 绑定的 C/C++ 编译产物随 Go 编译缓存复用

检查与发布包使用 `go.mod` 指定的 Go 版本：

- Windows amd64：桌面版 `aistudio2api-<版本>-windows-amd64.zip`，保留同名顶层目录，其中有 `aistudio2api.exe` 与 launcher `start.bat`；链接启用 `--gc-sections` / `--icf=safe`，7z 使用 ZIP Deflate 压缩
- macOS：最低 macOS 13.0，arm64 与 amd64 合并的桌面版，ad-hoc 签名的 `AIStudio2API.app` 打成 zip 与 LZMA 压缩的 dmg；两个架构分别设置 SpiderMonkey 与 libwebp 的头文件和链接路径
- Linux amd64：Ubuntu 22.04 / GTK 3 / WebKit2GTK 4.1 构建的 `aistudio2api-<版本>-linux-amd64.AppImage` 与 `.deb`
- Linux amd64/arm64、macOS amd64/arm64 与安卓 arm64：`aistudio2api-<版本>-<系统>-<架构>.tar.gz`，tar 保留同名顶层目录，其中只有 `aistudio2api`；外层由 7z 生成 gzip，不是 7z 格式

各平台的编译方式：

| 平台 | 编译方式 |
| --- | --- |
| Linux 命令行版与 Docker 镜像 | `zig cc` 以 musl 静态链接，不依赖系统 C 库 |
| Windows | 在 Ubuntu 上经 llvm-mingw 交叉编译 |
| 安卓 | NDK 编译，最低 API 级别 26，静态链接 C++ 运行库，只依赖安卓系统库 |
| macOS | 在 macOS 构建机上编译，两个架构并行 |

- 从源码构建镜像时，npm、Go 模块与编译缓存经 BuildKit 缓存挂载在多次构建间复用
- 安卓版的本地时区取 `TZ` 或系统设置（`getprop persist.sys.timezone`）
- macOS 各包中不含 cgo 的 Go 包先在 Linux 上编译，由 macOS 构建机复用

发布流程：

- 推送 `v*` 版本标签后自动创建 Release 并附上这些发布包；含 `-` 的标签发布为预发布版本
- 推送 `v*` 标签时，linux/amd64 与 linux/arm64 各用一个原生 runner。每个 runner 下载同次 `build-linux` 的对应架构发行包，再用 Bake 一次构建 `full` 和 `slim`，分别对应 Dockerfile 的 `release` 和 `release-slim`，不重复编译前端或 Go。本地从源码构建完整版时不指定 `--target`，精简版用 `--target slim`；两者都支持 `--build-arg VERSION=...`
- 两种镜像分别在 Debian 和 Alpine 中安装证书与时区数据；无浏览器目标跳过 Camoufox 下载和 GUI 依赖，内置浏览器目标按程序下载器的版本和 SHA-256 校验值预装上游 Linux 主包及独立 Windows 字体分包，不自行裁剪或重打包，并安装 fontconfig、Xvfb 与软件 GL。Compose 不固定 `TZ`，默认 UTC，保留管理登录及缺少 `ADMIN_PASSWORD` / `PROXY_API_KEY` 拒绝启动的校验
- 层缓存按架构与变体隔离。每个 runner 上传一个 digest artifact，内含 `full/` 和 `slim/` 两个目录；同一个 `docker-manifest` 任务按目录分别发布到本仓库 GHCR（本 fork 为 `ghcr.io/aueron1618/aistudio2api`）。`main` push 发布 `latest` / `main-<6位SHA>` 与 `slim` / `main-<6位SHA>-slim`；正式 tag 发布 `vX.Y.Z` / `X.Y.Z` 与 `vX.Y.Z-slim` / `X.Y.Z-slim` 并更新 `latest` / `slim`。预发布也保留各自的版本标签，但不覆盖滚动标签
- 每个架构在发布 digest artifact 前以 `--network none --read-only` 容器运行 CLI 帮助和镜像内容检查；两种镜像都检查证书与时区，内置版校验 Windows 字体、fontconfig 配置及 Xvfb，精简版（Alpine `slim`）确认未设置 `CAMOUFOX_PATH` 且没有 `/opt/camoufox`。每种 manifest 必须恰好收集本变体的两个架构 digest 才发布，避免混入另一种版本
- 普通构建产物在 Actions 中保留七天，Release 附件长期保留

Docker 下载的 artifact 名为 `packages-linux-<arch>`，内容为该架构的 `.tar.gz`；解包时只去掉一层目录，程序落在 `release/linux-<arch>/aistudio2api`，与 `release` / `release-slim` 目标的 COPY 路径一致。发布程序内的版本为 tag 或 7 位 SHA；镜像 `main-<6位SHA>` 是独立的镜像标签格式。

管理端“版本”页的在线更新由 `internal/app/update.go` 实现：

| 步骤 | 行为 |
| --- | --- |
| 读取版本 | `GET /api/update` 从 `aueron1618/AIStudio2API` 的 GitHub `/releases/latest` 跳转确认正式版本，从 `/releases.atom` 读取对应条目的纯文本说明，不调用 REST API。成功缓存一小时；失败后按限流恢复时间或默认 5 分钟再查，`?refresh=1` 可手动检查。请求经 `PROXY` 的第一个代理，未设置时经系统代理 |
| 更新方式 | 链接时写入更新管理方的构建为 `managed`；非正式语义版本（含预发布、构建元数据或提交 SHA）为 `development`；正式版本在容器标记存在时为 `container`，其他受支持平台为 `binary`，包括 Linux 桌面 AppImage 与 deb |
| 下载与校验 | `POST /api/update` 只在 `binary` 且有新版本时安装。安装时才查询本 fork 已确认 tag 的 REST 元数据，精确匹配当前平台资产，并核对其 SHA-256；缺少有效摘要或校验不符即停止。Windows 使用 `.zip`，Linux/macOS 命令行版使用 `.tar.gz`，macOS 桌面版使用 `darwin-universal.zip`，Linux 桌面版使用 `.AppImage` 或 `.deb` |
| 替换 | `replaceExecutable` 先解析符号链接定位真实可执行文件，在同目录写出 `.<文件名>.new`，把原文件改名为 `.<文件名>.old` 后换入新文件，失败时恢复原文件；Windows 上原文件改名为 `.aistudio2api.exe.old` 并隐藏，重启后由 `removeReplacedExecutables` 清理 |
| 重启 | 返回 202 后按收到 SIGTERM 的顺序停止 HTTP 服务、生成服务与 Camoufox（HTTP 服务最多等待进行中的连接 10 秒，之后断开），再以原参数加 `-open-ui=false` 启动新程序：Windows 上新进程沿用当前控制台，其他系统以 exec 替换当前进程 |
| 桌面版替换与重启 | Windows 与 macOS 桌面版经 Wails 更新器把新版本暂存到系统临时目录，返回 202 后启动更新辅助进程并按上一行的顺序退出；辅助进程等待原进程结束（最多 30 秒），替换可执行文件或 `AIStudio2API.app`，启动新版本后删除备份与暂存文件 |
| Linux 桌面版替换与重启 | 从 AppImage 运行时把新版本写到 `APPIMAGE` 所在目录后改名覆盖原文件；deb 安装时经 `pkexec apt-get install` 安装，桌面环境弹出管理员认证 |

`managed`、`development`、`container` 与已是最新版本时 `POST /api/update` 返回 409；页面每秒读取 `/api/status`，版本变化或返回 401 时刷新。

- 命令行版、Windows 桌面版与 AppImage 先从本 fork 已确认的发行 tag 读取 `update-manifest.json`。它的 `tag` 是目标版本且列有来自当前版本的差分时优先下载差分，否则下载发布包；清单、差分与完整资产仍须通过 GitHub 元数据的 SHA-256 校验，不使用其他仓库的直接更新链接
- 发布包从 `https://github.com/aueron1618/AIStudio2API/releases/download/<版本>/<文件名>` 下载。命令行版与 Windows 桌面版从中取出可执行文件，macOS 桌面版将 zip 交给 Wails 更新器，Linux 桌面版直接使用下载的 AppImage 或 deb
- 下载的发布包按当前系统与架构为 `aistudio2api-<版本>-<系统>-<架构>.zip`（Windows）或 `.tar.gz`，macOS 桌面版为 `aistudio2api-<版本>-darwin-universal.zip`，Linux 桌面版为 `aistudio2api-<版本>-linux-<架构>.AppImage` 或 `.deb`
- Linux 桌面版返回 202 后启动等待原进程结束的 `sh`，按收到 SIGTERM 的顺序退出，原进程结束后以无参数启动 AppImage 文件或 `/usr/bin/aistudio2api`，与 Windows 和 macOS 一样显示主窗口

分发方从源码编译时用两个链接参数写入版本号与更新管理方：

```bash
go build -trimpath -ldflags "-X github.com/Mag1cFall/AIStudio2API/internal/app.version=v0.2.14-magpie.1 -X github.com/Mag1cFall/AIStudio2API/internal/app.managedBy=Magpie" -o aistudio2api ./cmd/aistudio2api
```

| 参数 | 作用 |
| --- | --- |
| `internal/app.version` | 管理端与 `/api/status` 显示的版本号，不写时读取 Go 构建信息 |
| `internal/app.managedBy` | 更新管理方名称；写入后更新方式为 `managed`，`GET /api/update` 只返回当前版本与 `managed_by`，不访问 GitHub，`POST /api/update` 返回 409，“版本”页显示更新由该分发方管理 |


源码提交包含协议实现、前端源码和公开文档。本机账户状态、Cookie、token、proof、提示正文、响应正文和运行产物留在本机。
