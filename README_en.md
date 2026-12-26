<div align="center">

# AI Studio to OpenAI, Anthropic & Gemini Compatible API

<p align="center">
  <a href="README.md">中文</a>
  &nbsp;|&nbsp;
  <a href="README_en.md"><b>English</b></a>
</p>

<p>
  <b>A High-Performance Go Proxy Server</b><br>
  Converts the Google AI Studio web protocol into OpenAI, Responses, Anthropic, and Gemini compatible APIs
</p>

<p>
  Playground Generation Channel &nbsp;•&nbsp;
  Build Code Assistant Chat Channel &nbsp;•&nbsp;
  High-Concurrency Multi-Account<br>
  Camoufox and SpiderMonkey WAA Backends &nbsp;•&nbsp;
  Claude Code, Codex, and Other Agent Clients &nbsp;•&nbsp;
  Nano Banana, TTS, and Omni
</p>

</div>

<table>
  <tr>
    <td width="33%" valign="top"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/accounts-dark.webp"><img src="docs/images/accounts-light.webp" alt="Accounts"></picture><br><b>Accounts</b><br>Tier, state</td>
    <td width="33%" valign="top"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/usage-dark.webp"><img src="docs/images/usage-light.webp" alt="Usage"></picture><br><b>Usage</b><br>Cost, latency</td>
    <td width="33%" valign="top"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/logs-dark.webp"><img src="docs/images/logs-light.webp" alt="Logs"></picture><br><b>Logs</b><br>Per request</td>
  </tr>
  <tr>
    <td width="33%" valign="top"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/models-dark.webp"><img src="docs/images/models-light.webp" alt="Models"></picture><br><b>Models</b><br>Live catalog</td>
    <td width="33%" valign="top"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/settings-dark.webp"><img src="docs/images/settings-light.webp" alt="Settings"></picture><br><b>Settings</b><br>All options</td>
    <td width="33%" valign="top"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/image-dark.webp"><img src="docs/images/image-light.webp" alt="Images"></picture><br><b>Images</b><br>Create, edit</td>
  </tr>
  <tr>
    <td colspan="3" valign="top"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/chat-dark.webp"><img src="docs/images/chat-light.webp" alt="API playground" width="100%"></picture><br><b>API playground</b><br>AI Studio chat with thinking and code</td>
  </tr>
</table>

**Get started in three steps**: download a [release from this fork](https://github.com/aueron1618/AIStudio2API/releases) and launch it → add a Google account on the Accounts page → click "Start service" and use `http://127.0.0.1:2048` as the Base URL of your OpenAI, Anthropic or Gemini client

## 🧩 The Google proxy family

The three projects connect to AI Studio, the Gemini web app and Antigravity, and serve their models through OpenAI, Anthropic and Gemini compatible APIs for Agent clients such as Claude Code and Codex and for chat front ends such as SillyTavern.

<table>
  <tr>
    <td width="33%" valign="top">
      <p align="center"><a href="https://github.com/Mag1cFall/AIStudio2API"><img src="build/appicon.png" width="72" alt="AIStudio2API"></a><br>
      <a href="https://github.com/Mag1cFall/AIStudio2API"><b>AIStudio&shy;2API</b></a></p>
      Camou&shy;fox or in-process Spider&shy;Monkey generates the official WAA proof, so accounts chat as on the website
    </td>
    <td width="33%" valign="top">
      <p align="center"><a href="https://github.com/Mag1cFall/Gemini-Web2API"><img src="https://raw.githubusercontent.com/Mag1cFall/Gemini-Web2API/main/internal/desktop/icon.png" width="72" alt="Gemini-Web2API"></a><br>
      <a href="https://github.com/Mag1cFall/Gemini-Web2API"><b>Gemini-Web&shy;2API</b></a></p>
      Imports accounts from the local Chrome in one click and runs on plain HTTP, with a guest session when signed out
    </td>
    <td width="33%" valign="top">
      <p align="center"><a href="https://github.com/Mag1cFall/Antigravity2API"><img src="https://raw.githubusercontent.com/Mag1cFall/Antigravity2API/main/internal/desktop/icon.png" width="72" alt="Antigravity2API"></a><br>
      <a href="https://github.com/Mag1cFall/Antigravity2API"><b>Antigravity&shy;2API</b></a></p>
      Emulates only the official Windows client, matching TLS, request envelope and companion requests field by field
    </td>
  </tr>
</table>

---

## Core Capabilities

- **Fixed Channel URLs**: This fork's `UPSTREAM_CHANNELS` retains both Playground and Build by default. `/v1` uses Playground and `/build/v1` uses Build without cross-channel fallback. Upstream has disabled generation through the legacy Build app proxy; its `PROXY_GENERATION_DISABLED` reason is returned unchanged. On free accounts both channels share one daily request count per model
- **Build Chat Models**: Every model selectable in the Build chat panel is also listed as `<model>-build` (for example `gemini-3.8-flash-build`; can be turned off under “Runtime & channels” in Settings), answered by the Build code assistant with its system prompt
  - Supports function calling, tool-result continuation, and Google Search; usage is billed to the Build chat quota (free requests or the Google AI subscription)
  - Each account uses one Build app, and the same conversation continues in that app, including after a service restart
  - ⚠️ Every request to these models carries the Build code assistant's own injected system prompt, which shapes the answer's style, format, and persona. Accounts that used `-build` models have been flagged in batches by Google's risk controls
  - Pick a few accounts under “Dedicated Build chat accounts” in “Runtime & channels” and the `-build` models use only those accounts while other models stop using them, keeping your everyday accounts apart from `-build`
- **High-Concurrency Multi-Account**: Detects Free, Pro, Ultra, and Plus benefits and routes across accounts by the live model catalog with round-robin or fill-first
- **Low-Memory WAA Backends**: In-process SpiderMonkey generates official proofs by default without a resident browser. Workers start on demand and close after 30 idle seconds with the default zero warm pool. Camoufox remains optional; legacy `WAA_BACKEND=go` is accepted as an alias for `spidermonkey`
- **Four API Protocols**: OpenAI Chat Completions, OpenAI Responses, Anthropic Messages, and Gemini GenerateContent; Responses supports context compaction through `/v1/responses/compact` and `compaction` and `compaction_trigger` input items, and Anthropic Messages supports `context_management` tool-result and thinking clearing and threshold compaction
- **Client Access Page**: The Access page generates configuration and request examples by client, capability, and endpoint for Claude Code, Codex, OpenCode, pi, omp, dsh, OpenClaw, Hermes, Magpie, Antigravity CLI, and other clients. File operations and other client tools run on the client; native web search in Claude Code, Codex, and omp can map to Google Search, with search and media still depending on the selected model, protocol, and channel

## Features

- **Native Streaming**: Text, reasoning summaries, function calls, Google tools, media, and usage
- **Function Tools**: Tool calls, continuation, selection, and strict argument validation across all four protocols, including union types and open parameter schemas
- **Optional Anti-Truncation**: Disabled by default with `ANTI_TRUNCATION=false`. When enabled, `抗截断-` model variants carry the answer through an internal function and restore a normal client response. This is independent of `AUTO_CONTINUATION` and does not guarantee that upstream truncation disappears
- **Independent Thinking and Text Options**: `THINKING_GUARD=false` and `USER_MESSAGE_REWRITE=off` are disabled by default. Brief reasoning guidance and Chinese user-text rewriting can be enabled separately and scoped by `SILLYTAVERN_API_KEYS`, without affecting anti-truncation models or auto-continuation; neither guarantees avoiding upstream content filters
- **TTS Speech Generation**: Gemini TTS models for single-speaker and multi-speaker audio
- **Image Generation**: Nano Banana image generation
- **Video Generation**: Gemini Omni generates video tasks and image-to-video; Gemini Omni accepts text, image, and video input and returns text and MP4 video through the four generation APIs
- **Deep Research**: Pro and Ultra accounts can run Deep Research through the four generation APIs and the Interactions `agent` field, returning the research process, a cited report, and charts
- **Agents and Antigravity**: Playground uses the selected account's catalog to distinguish an agent (`interaction_agent`) from a regular model routed through Interactions (`interaction_model`). Either can be a background task (`interaction_task`). The playground exposes the agent's supported tools and settings, including Antigravity's catalog-defined model choices. Build keeps its own routes
- **Decision Model**: `gemini-decision-1` answers many yes/no, choice, and score questions about one shared input in a single call to `/v1beta/decisions`, returning calibrated probabilities and confidence; input can be text, images, audio, video, and PDF, and only input tokens are billed; this model is hidden on the AI Studio website, where choosing it only shows sample apps, and this service can use it directly
- **YouTube Input**: YouTube video URLs are read as external video attachments; with `YOUTUBE_LINKS` enabled, YouTube links in message text are read as video too
- **Video Understanding Controls**: Gemini and Interactions support per-video start/end offsets, sampling rates greater than 0 and up to 24 FPS, and static/agentic processing; agentic results preserve server-side processing steps and conversation history
- **Smart Model Switching**: Discover models from AI Studio and route through the `model` field; with `DISCOVER_HIDDEN_MODELS` enabled, models that AI Studio hasn't made public yet are added to the model list once the account is confirmed to be able to use them; the Model catalog page chooses per model whether it is shown in the API
- **Google Tools**: Search, Image Search, URL Context, Code Execution, and Maps
- **Files and Transcribe**: File upload, metadata, content, deletion, and audio transcription
- **Live and Robotics**: WebSocket text, audio, JPEG images, media end, tool calls, resumption, and interruption; Live clients of the Google Gen AI SDKs connect directly
- **Anti-Fingerprinting**: Each account keeps a stable Firefox fingerprint and network exit, and the official WAA runs in the Firefox page environment of SpiderMonkey or in a Camoufox page
- **GUI Launcher**: Manage accounts, service controls, live logs, models, requests, usage (broken down by masked API key once several keys are in use), account pool quota by model or account, and configuration in the web UI. The UI supports dark and light themes and seven languages: 简体中文, 繁體中文, English, 日本語, 한국어, Français, and Deutsch
- **Desktop App**: Windows, macOS, and Linux desktop apps show the management UI in a window and keep running after it closes when a system tray is available. On Linux without a tray host, closing the window exits the app
- **Online Update**: The Version page reads releases from `aueron1618/AIStudio2API`, never the upstream repository. Desktop apps and Linux/macOS/Android command-line builds can download, verify, and restart, preferring a version-matched binary delta patch and downloading the full release package when none fits. Linux AppImages are replaced in place; deb updates request administrator authentication. If the new version has not started within a minute, the browser console reports how to reopen the app and where its logs are. Development builds require rebuilding; containers update with the image
- **Modular Architecture**: Go handles protocols, scheduling, APIs, and management; SpiderMonkey or Camoufox runs WAA, with Camoufox prepared on demand for browser login

## System Requirements

- **Windows Release Runtime**: Windows 10 or later
  - On systems without the WebView2 Runtime, the desktop app asks whether to download it from Microsoft; the Microsoft installer shows the progress in its own window
  - During the installation the management UI can be opened in the browser from the tray; the desktop window opens once it finishes
  - If you cancel or the installation fails, the management UI opens in the default browser
- **macOS Desktop App**: macOS 13 or later, universal for Apple silicon and Intel
- **Linux Desktop App**: Built on Ubuntu 22.04 with GTK 3 and WebKit2GTK 4.1, for systems such as Ubuntu 22.04, Debian 12, or later. The deb installs these and the Camoufox libraries; the AppImage also needs the Camoufox libraries listed on the next line
- **Linux Release Runtime**: Extract `aistudio2api-<version>-linux-<amd64-or-arm64>.tar.gz`, enter the matching directory, and run `./aistudio2api`. Camoufox needs the Firefox system libraries and Xvfb; on Debian/Ubuntu run `sudo apt-get update && sudo apt-get satisfy -y "libgtk-3-0, libasound2t64 | libasound2, libx11-xcb1, xvfb"`
- **Source Build**: Go 1.27.5+, Node.js 24.15 with npm 11 recommended (Node.js 22.18+, 24.11+, or 26+ also supported), and CGO enabled. Use UCRT clang from [llvm-mingw](https://github.com/mstorsjo/llvm-mingw/releases) on Windows, Xcode Command Line Tools on macOS, [Zig](https://ziglang.org/download/) 0.16 on Linux, or NDK/Termux clang on Android, plus the platform's SpiderMonkey and libwebp static libraries from the Releases of [Mag1cFall/firefox](https://github.com/Mag1cFall/firefox/releases) and [Mag1cFall/libwebp](https://github.com/Mag1cFall/libwebp/releases)
- **Operating System**: Windows, macOS, Linux, Android (Termux)
- **Memory**: In-process SpiderMonkey with no resident Workers by default; cold starts and large contexts require extra memory. The native JS heap is not directly limited by Go's `GOMEMLIMIT`, so monitor process RSS. See [runtime memory](docs/memory.md) (Chinese).
- **Android Release Runtime**: Android 8.0 or later on 64-bit ARM, running in Termux; see [Method 5](#method-5-android-termux)
- **Network**: Stable internet connection to Google AI Studio

The frontend's supported Node versions follow `web/package.json` `engines.node`; `npm run dev/build/test` use the local Vite+ `vp` runner. Native libraries must match: SpiderMonkey uses `v159.0-aistudio2api.7`, and libwebp remains `v1.6.0-aistudio2api.1`. The optional browser is `159.0-beta.44-stealth.2` from [Mag1cFall/camoufox](https://github.com/Mag1cFall/camoufox/releases), separate from this fork's application releases.

## Installation

### Method 1: Windows One-Click Start (Recommended)

Download `aistudio2api-<version>-windows-amd64.zip` from [this fork's Releases](https://github.com/aueron1618/AIStudio2API/releases), extract it, enter the matching directory, and double-click `aistudio2api.exe`:

- The desktop window shows a startup screen until the management service is ready. The default SpiderMonkey backend does not download or keep a browser running just to start the console
- Closing the window keeps the app running in the system tray: double-click the tray icon to show the window and right-click it for the tray menu; the menu shows the window, opens the management UI in the browser, turns start at login on or off, or quits
- Double-clicking `aistudio2api.exe` again brings back the running window
- Before deleting the app, turn off start at login in the tray menu; after deleting the extracted folder, remove the window data and account lock files in `%LocalAppData%\AIStudio2API\` by hand

To start from source:

```powershell
git clone https://github.com/aueron1618/AIStudio2API.git
cd AIStudio2API
copy .env.example .env
cd web
npm ci
npm run build
cd ..
mkdir spidermonkey
curl.exe -L -o spidermonkey\windows.tar.gz https://github.com/Mag1cFall/firefox/releases/download/v159.0-aistudio2api.7/spidermonkey-v159.0-aistudio2api.7-windows-amd64.tar.gz
tar -xzf spidermonkey\windows.tar.gz -C spidermonkey
mkdir libwebp
curl.exe -L -o libwebp\libwebp.tar.gz https://github.com/Mag1cFall/libwebp/releases/download/v1.6.0-aistudio2api.1/libwebp-v1.6.0-aistudio2api.1-windows-amd64.tar.gz
tar -xzf libwebp\libwebp.tar.gz -C libwebp
$env:CC = "x86_64-w64-mingw32-clang"
$env:CXX = "x86_64-w64-mingw32-clang++"
$env:CGO_ENABLED = "1"
$env:CGO_CPPFLAGS = "-I$PWD\spidermonkey\include -I$PWD\libwebp\include"
$env:CGO_LDFLAGS = "-L$PWD\spidermonkey\lib -L$PWD\libwebp\lib"
go build -tags desktop,production -ldflags="-H windowsgui" -o aistudio2api.exe ./cmd/aistudio2api
.\aistudio2api.exe
```

`x86_64-w64-mingw32-clang` comes from the llvm-mingw `ucrt-x86_64` package; add its `bin` directory to `PATH` after extracting it.

The retained `start.bat` only launches the existing executable, waits for exit and forwards options unchanged. It does not install dependencies or build source. See the [Windows development server](docs/development.md#windows-开发服务器) for a native build with isolated data. Local development scripts that force `CGO_ENABLED=0` must be adjusted for the native toolchain.

With `WAA_BACKEND=camoufox`, the program prepares Camoufox for the current platform in `runtime/camoufox/` in the background once the console is up, and the generation service becomes ready when preparation finishes. The console shows download progress, and public API requests waiting on that browser get a 503 reporting it. The default SpiderMonkey backend prepares Camoufox only for explicit browser sign-in or browser-based Cookie verification; HTTP Cookie verification requires no browser:

- The download goes through the first proxy in `PROXY`, or the system proxy when it is unset
- When the download is interrupted or receives no data for 30 seconds, the console shows the reason and offers a retry, which resumes from the downloaded part
- `CAMOUFOX_PATH` (executable file or installation directory) and `CAMOUFOX_VERSION` (a browser release tag from `Mag1cFall/camoufox`) override the managed Camoufox build; when both are set, `CAMOUFOX_PATH` takes precedence. Account fingerprints always follow the built-in version, so other versions show a mismatch warning in the console and logs and are not recommended, and features requiring missing custom patches fail with a clear error when used. On Linux and macOS, the Windows fingerprint font pack (`runtime/camoufox-win-fonts/`) is downloaded or reused on the first Camoufox sign-in, verification, or `WAA_BACKEND=camoufox` startup

### Method 2: macOS and Linux Desktop App

Releases include macOS builds only when the repository variable `BUILD_MACOS` is set to `true`. Download `aistudio2api-<version>-darwin-universal.dmg`, open it, and drag `AIStudio2API.app` into Applications. The app is ad-hoc signed; when the system blocks the first launch, click "Open Anyway" in System Settings → Privacy & Security, or run:

```bash
xattr -dr com.apple.quarantine /Applications/AIStudio2API.app
```

On macOS, closing the window keeps the app running in the menu bar: click the menu bar icon to show the window, right-click it to open its menu, and click the Dock icon or open the app from Applications again to show the window.

On Linux, make `linux-amd64.AppImage` executable and run it, or install `linux-amd64.deb` and start AIStudio2API from the application menu:

```bash
chmod +x aistudio2api-<version>-linux-amd64.AppImage
./aistudio2api-<version>-linux-amd64.AppImage
sudo apt install ./aistudio2api-<version>-linux-amd64.deb
```

The desktop app keeps `.env`, `auth/`, and `runtime/` in:

- macOS: `~/Library/Application Support/AIStudio2API/`
- Linux: `~/.config/AIStudio2API/`

Before deleting the app, turn off start at login in the tray menu; after the app is deleted, the folder above and `AIStudio2API/` in the user cache folder (`~/Library/Caches/AIStudio2API/` on macOS, `~/.cache/AIStudio2API/` on Linux) stay in place and can be removed by hand.

Run `setup` and other commands with the desktop executable in a terminal, such as `/Applications/AIStudio2API.app/Contents/MacOS/aistudio2api setup --login`; the deb installs the executable as `aistudio2api`.

### Method 3: Linux and macOS Source Build

#### 1. Install Dependencies

- Go 1.27.5 or later
- Node.js 24.15 with npm 11 is recommended; Node.js 22.18+, 24.11+ or 26+ is also supported
- A C/C++ compiler: Xcode Command Line Tools on macOS, [Zig](https://ziglang.org/download/) 0.16 on Linux

#### 2. Clone the Project

```bash
git clone https://github.com/aueron1618/AIStudio2API.git
cd AIStudio2API
cp .env.example .env
```

#### 3. Build and Run

```bash
cd web
npm ci
npm run build
cd ..
arch=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
platform=$([ "$(uname -s)" = Darwin ] && echo darwin || echo linux)
mkdir -p spidermonkey
curl -L https://github.com/Mag1cFall/firefox/releases/download/v159.0-aistudio2api.7/spidermonkey-v159.0-aistudio2api.7-$platform-$arch.tar.gz | tar -xz -C spidermonkey
mkdir -p libwebp
curl -L https://github.com/Mag1cFall/libwebp/releases/download/v1.6.0-aistudio2api.1/libwebp-v1.6.0-aistudio2api.1-$platform-$arch.tar.gz | tar -xz -C libwebp
export CGO_ENABLED=1 CGO_CPPFLAGS="-I$PWD/spidermonkey/include -I$PWD/libwebp/include" CGO_LDFLAGS="-L$PWD/spidermonkey/lib -L$PWD/libwebp/lib"
if [ "$platform" = darwin ]; then
  go build -o aistudio2api ./cmd/aistudio2api
else
  target=$(uname -m)-linux-musl
  CC="zig cc -target $target" CXX="zig c++ -target $target" go build -tags netgo,osusergo -ldflags="-linkmode external -extldflags -static" -o aistudio2api ./cmd/aistudio2api
fi
./aistudio2api
```

Linux and macOS also default to in-process SpiderMonkey. Source builds require CGO, a C/C++ compiler, and the matching static library; `CGO_ENABLED=0` is not supported. Camoufox is prepared only for browser sign-in, browser-based cookie verification, or the optional browser backend. HTTP cookie verification needs no browser.

### Method 4: Docker

```bash
mkdir aistudio2api && cd aistudio2api
curl -fsSLO https://raw.githubusercontent.com/aueron1618/AIStudio2API/main/docker-compose.yml
mkdir data
# Replace the placeholders below with two different strong secrets
cat > .env <<'EOF'
PROXY_API_KEY=<API key>
ADMIN_USERNAME=admin
ADMIN_PASSWORD=<console password>
EOF
chmod 600 .env
docker compose up -d
```

The image supports linux/amd64 and linux/arm64, and the service listens on `0.0.0.0:2048` inside the container. Compose explicitly enables console login and passes administrator credentials and the API key from the adjacent `.env` file (or host environment variables) into the container. Startup is rejected if `ADMIN_PASSWORD` or `PROXY_API_KEY` is missing. This `.env` file supplies Compose interpolation values; its entire contents are not automatically passed into the container.

Two image variants are available. Both default to in-process SpiderMonkey and a zero warm pool:

| Variant | Rolling tag | Main commit tag | Pinned version tags |
| --- | --- | --- | --- |
| Bundled browser (default) | `latest` | `main-<6-char SHA>` | `vX.Y.Z`, `X.Y.Z` |
| Slim (Alpine, no browser) | `slim` | `main-<6-char SHA>-slim` | `vX.Y.Z-slim`, `X.Y.Z-slim` |

The browser variant installs the upstream Camoufox archive for the target architecture and the separate Windows font archive. It uses the same versions and SHA-256 checksums as the application downloader and does not prune or repack either archive. The image includes fontconfig, Xvfb and software GL libraries. Offline, read-only CI checks the integrity of the installed fonts. `CAMOUFOX_PATH=/opt/camoufox/camoufox-bin` avoids runtime downloads for sign-in, browser-based cookie verification and the browser backend. Bundling the browser does not launch it. This variant requires GitHub Releases access during the build.

Compare image sizes using the same metric: registry layers are compressed, extracted image files are larger, and the containerd image store may retain both compressed layers and unpacked snapshots. Docker disk usage is therefore not the download size.

The `slim` variant is based on Alpine 3.21 and contains only the application (including statically linked SpiderMonkey and libwebp), system certificates and timezone data, without Camoufox, its fonts or GTK/Xvfb/GL dependencies, making it significantly smaller. Its build does not download a browser. Keep `WAA_BACKEND=spidermonkey` and add accounts through **HTTP cookie verification**, existing authentication files or remote pairing. Browser sign-in, default browser-based cookie verification and `WAA_BACKEND=camoufox` require the bundled-browser variant. The slim image does not disable the application's on-demand downloader; do not invoke those browser features in this variant.

Pushes to this repository's `main` and `v*` tags build and publish separate multi-architecture images for both variants at `ghcr.io/aueron1618/aistudio2api`. A `main` push updates `latest` / `slim` and creates the corresponding `main-<6-char SHA>` / `main-<6-char SHA>-slim` tags. Stable version tags also update `latest` / `slim`; prerelease tags do not. CI reuses the Linux static packages from the same run instead of rebuilding the frontend and Go binary. Every variant and architecture runs an offline, read-only smoke test, and each variant manifest requires both architecture digests. HTML previews also use port `2050`.

To select the slim variant, change the existing Compose service's `image` and `build` fields as follows, leaving its other settings unchanged. `build.target` also selects the correct variant when using `--build`:

```yaml
image: ghcr.io/aueron1618/aistudio2api:slim
build:
  context: .
  target: slim
```

Build each variant from source:

```bash
docker build -t aistudio2api:latest .
docker build --target slim -t aistudio2api:slim .
```

Omitting `--target` still builds the bundled-browser variant.

`data/` holds the application's `.env`, `auth/`, and `runtime/`. In the bundled-browser variant, the browser is outside the `/data` mount and is updated with the image; the old `data/runtime/camoufox/` browser directory does not need to be migrated. To migrate an existing installation, copy these three items into `data/` and configure administrator credentials and the API key in the `.env` next to the Compose file. Container environment variables normally take precedence over `data/.env`, with an exception for API keys: changing `PROXY_API_KEY` in the console updates authentication immediately and writes `PROXY_API_KEY_WEB_OVERRIDE=true` to `data/.env`. The saved keys retain precedence after restart instead of being replaced by Compose's old value; remove this marker and restart to restore environment precedence. Other injected settings, including administrator credentials, still follow Compose. The container runs as root, so files the service writes in `data/` are owned by root; edit them with `sudo` on Linux hosts.

- Open `http://server-ip:2048/login` and sign in with the administrator credentials to access the console; the default username is `admin`. `PROXY_API_KEY` separately protects generation APIs. Use an HTTPS reverse proxy for public deployments, preserving the original `Host` and setting `X-Forwarded-Proto: https`.
- Add accounts: copy `auth/<Google email>/` from a computer that can sign in to Google into `data/auth/`, or click "Add remotely" on the console Accounts page to get a pairing token, open an SSH tunnel with `ssh -L 2048:127.0.0.1:2048 <server>`, and run `setup --remote http://127.0.0.1:2048` on that computer.
- Add accounts: the bundled-browser variant supports "Sign in with browser" in the console. Both variants support pasting cookies with HTTP verification, or copying `auth/<Google email>/` from a computer that can sign in to Google into `data/auth/`.
- `PROXY` and account proxies are reached from inside the container; when the proxy runs on the host, use the host's LAN address and allow LAN connections on the proxy.
- The container defaults to UTC without a fixed `TZ`. Service logs and daily ledger totals use the server time zone. To change it, add `TZ: <IANA time zone>` under the existing `environment` mapping without replacing the authentication and API-key entries. Unspecified locale and time zone for new accounts follow the exit IP location; CDP imports first use the browser's region. Account time zones can also be set individually.
- After editing the `.env` next to the Compose file or `docker-compose.yml`, run `docker compose up -d --force-recreate`; `restart` alone does not update container environment variables. Use `docker compose restart` after editing settings in `data/.env` that are not overridden by environment variables. Run `docker compose pull && docker compose up -d` to update the image, and `docker compose up -d --build` in the source directory to build from source.

### Method 5: Android (Termux)

Run these in the home directory of [Termux](https://github.com/termux/termux-app#installation); programs in the phone's shared storage cannot be executed:

Use these commands when this fork's release includes an `android-arm64` asset. Otherwise build from source as described in the development guide, without replacing the program with another repository's release.

```bash
version=$(curl -fsSLo /dev/null -w '%{url_effective}' https://github.com/aueron1618/AIStudio2API/releases/latest | sed 's#.*/##')
curl -L https://github.com/aueron1618/AIStudio2API/releases/download/$version/aistudio2api-$version-android-arm64.tar.gz | tar -xz
cd aistudio2api-$version-android-arm64
./aistudio2api
```

- Open `http://127.0.0.1:2048` in the phone's browser; run `termux-wake-lock` to keep the service running while the screen is locked
- After you switch to another app, the phone may pause Termux and the page stops responding; allow Termux to run in the background in the phone's battery or app settings
- Add accounts with "Paste cookies", or copy `auth/<Google email>/` from a computer into `auth/` in the program folder and restart the program; browser sign-in and the Camoufox backend are not available on Android

For building from source, see [Development and contribution](docs/development.md#1-环境首次配置与启动).

## Quick Start

### First-Time Use (Authentication Required)

1. **Start the app**:
   - Double-click `aistudio2api.exe` on Windows
   - Start the macOS or Linux desktop app from the application menu, or run `./aistudio2api` for the command-line build
   - The desktop app opens the management UI in its window; the command-line build opens `http://127.0.0.1:2048` in the browser
   - Without auto-start enabled, the initial state is `STOPPED`; Logs opens by default, so switch to Accounts to add an account

2. **Add accounts**:
   - Open Accounts and click "Add account" to pick a method
   - "Import from Chrome" supports selecting multiple local Chrome accounts. A verified account with the same email can be reimported in place while keeping its configuration and resource ownership. Raw Cookie/CDP imports do not overwrite existing accounts
   - "Paste cookies" accepts pasted text or a file: Cookie headers, multiline text, Cookie-Editor JSON arrays, storage-state JSON with a `cookies` array, or Netscape files. Each item is limited to 1 MiB in UTF-8 and 1000 cookies. Valid `SAPISID`, `__Secure-1PAPISID` and `__Secure-3PAPISID` cookies are required. Copy the complete header from Network; `document.cookie` omits HttpOnly cookies. Verification defaults to a headless browser, with HTTP verification available explicitly; failures never switch methods automatically. Successful verification detects the real email and saves rotated cookies without overwriting existing accounts
   - `POST /api/accounts/import/cookies` uses `{items:[{email?,cookies?,cdp?,auth_user,method?}],proxy?,locale?,timezone?}`, with at most 100 items and an 8 MiB JSON body per batch. `method` belongs to each item and defaults to `browser`; select `http` explicitly. `auth_user` is the `/u/N/` session index from 0 to 9 and defaults to 0. Uploaded `email` is not trusted identity; management authentication and same-origin checks apply
   - Creation, re-login, Chrome import, and Cookie import return `202 {task}`, not synchronous success. Read item results through `GET /api/accounts/tasks` or SSE `account_tasks`. Clearly invalid `method` / `auth_user` values return 400 before acceptance; parse, verification, and duplicate-account failures appear in `task.items[].code`. The old synchronous 201 single-object import is no longer supported
   - Completing an HTTP import task means authentication was verified and committed. It does not start WAA or a browser to synchronize a new PageCatalog; a later explicit service start or refresh loads that catalog within the Worker budget. Catalog, WAA, generation, and Drive authorization readiness are separate checks
   - Only Google cookies are imported, not uploaded identity/OAuth metadata. Expired cookies are not extended, and Chrome renewal material and interactive Drive authorization are not obtained. Import only your own accounts over HTTPS or an SSH tunnel, and never share or commit cookies
   - "Import from an antidetect browser" lists the windows signed in to AI Studio in local antidetect browsers and Chromium with their language and time zone; select them and import, and each account keeps the language and time zone of its browser. The browser needs remote debugging enabled
   - "Sign in with browser" opens an isolated Camoufox window, detects the email after login, authorizes Google Drive, and saves the account; when Google asks to verify your identity, confirm it in that window or on your phone
   - When the server has no graphical display, or the console is opened from another computer or through a reverse proxy, Camoufox for "Sign in with browser" and "Sign in again" runs headless on the server and its screen appears in a full-screen sign-in window in the console, where you click, type and paste; Cancel ends the sign-in
   - Proxy, locale and time zone can be set in import, sign-in and edit dialogs. New account regions are not prefilled; the current fields accept manually entered locale/IANA time zones rather than preset choices. In the cookie dialog the optional fields are under "More settings". The server fills unspecified regions from the exit IP location, with CDP imports first using the browser's region. Saving updates the account configuration, not only the UI language
   - Above the account list, each exit IP is shown with the number of accounts that reach Google through it, and an exit IP shared by several accounts is highlighted in yellow

3. **Start the API**:
   - Click "Start service" to start the data plane
   - The state advances through `LAUNCHING` to `RUNNING`; "Stop service" cancels an in-progress launch
   - Use Logs to confirm account, model, and request status
   - The API listens on `http://127.0.0.1:2048` by default

4. **Send a request**: Configure your client as described in [API Usage](#api-usage)

| Account state | Available actions |
| --- | --- |
| `ready` | Edit, disable, refresh, delete |
| `disabled` | Edit, enable, delete |
| `auth_required` | Edit, disable, log in again, refresh, delete |
| `restricted` | Edit, disable, refresh to verify again, delete |

"Log in again" appears only when the account state is `auth_required`.

Add more accounts on the same page; [Account Management](#account-management) covers the complete state and action list.

Closing or refreshing the page, or hiding the sign-in window, does not cancel an accepted task. `DELETE /api/accounts/tasks/{id}` cancels the task, waits for execution to release its resources, returns 204, and removes the record. Tasks canceled by service stop without DELETE remain `failed`, with unfinished items carrying `code=account_task_canceled`. Account tasks are held only in the management process and do not resume after a process restart.

### Daily Use (With Existing Authentication)

1. Double-click `aistudio2api.exe` or start the desktop app from the application menu; run `./aistudio2api` for the command-line build
2. Click "Start service" to enable the APIs; with `AUTO_START=true`, the service starts together with the manager; while it starts or stops, the sidebar shows the current step and elapsed time
3. "Stop service" cancels an in-progress launch or active requests and closes WAA workers while the management UI and Logs remain available
4. Click "Start service" again to resume the APIs

When you save changes in Settings:

| When | Settings |
| --- | --- |
| Next request, no restart | Most settings, including API keys and their account bindings, console login, channels, timeouts, hedging, rewrites and logging. Changes to the proxy, proxy pool, `CAMOUFOX_HEADED`, or `CAMOUFOX_BROWSER_MODE` rebind affected workers after their in-flight requests finish. |
| Next generation-service start | `WAA_BACKEND` and `AISTUDIO_AUTH_STATES`. If the service is running, Settings offers a restart; this interrupts active requests. If it is stopped, start it normally. |
| After restarting the management process | `LISTEN_ADDR` and `PREVIEW_LISTEN_ADDR`. Restarting just the generation service does not change either listener. |
| Next program launch | `AUTO_START`. Saving it does not start or stop the current service. |

Saving does not restart an in-flight request. `ANTI_TRUNCATION` applies to new requests; the separate `AUTO_CONTINUATION` switch can stop an unsent continuation round without interrupting the round already in progress.

Exiting:

- With a system tray available, closing the desktop window keeps the app running; choose Quit in the tray menu to exit the manager. On Linux without a tray host, closing the window exits the app
- For the command-line build, press `Ctrl+C` in the launch window or close that window to exit the manager; closing the browser tab does not stop the manager

### Commands

On Windows, run these commands for the desktop app as `cmd /c start /wait aistudio2api.exe <arguments>`; the command line returns after the program exits.

`aistudio2api`: Starts the manager and opens the management UI, in a window for the desktop app or in the browser for the command-line build.

`aistudio2api -open-ui=false`: Starts the manager without opening a window or the web UI; a tray icon appears when the desktop environment provides a system tray.

`aistudio2api setup`: Imports accounts.

- Without options it scans local Chrome accounts; `--email` or `--profile` selects a Chrome account
- `--locale` and `--timezone` set the account locale and time zone; when omitted they follow the location of the exit IP; the time zone is an IANA name such as `Asia/Shanghai`, and an invalid one is rejected
- Isolated login: `aistudio2api setup --login`, which needs a graphical display; without one, start the service and sign in with "Sign in with browser" in the console
- File import: `aistudio2api setup --storage-state <file>`
- Cookie import: `aistudio2api setup --cookie-file <file>`, `aistudio2api setup --cookie "<Cookie request header>"`, or `aistudio2api setup --cdp <debugging address>`
  - The account email is detected from the cookies, and an account imported with `--cdp` keeps the language and time zone of that browser
  - When the cookies come from a browser signed in to several Google accounts, `--authuser N` selects the account at `/u/N/` on the official site

`aistudio2api setup --remote https://<remote-instance>`: Adds accounts to a remote instance.

- Click "Add remotely" on the remote instance's Accounts page; the dialog shows the full command. Copy it with one click and run it on a computer that can sign in to Google: `cmd /c start /wait aistudio2api.exe setup --remote <address> --token <token>` on Windows, `./aistudio2api setup --remote <address> --token <token>` on other systems
- The account source is "That computer's Chrome accounts" or "Sign in in a new window" (which adds `--login`)
- Without `--token`, the command reads the token from standard input
- While the dialog is open it keeps a token that is still valid and replaces it when it expires; "New token" replaces it at once and the old token stops working
- Only the computer that imported an account from its Chrome can renew that account: after uploading such accounts the command stays in the foreground, sends their new sessions to the remote instance right away and every 100 minutes, and retries 5 minutes after a failed renewal; it stops renewing an account once the remote instance has deleted it or its renewal credential is invalid
- Keep that window open; after restarting the computer, run `aistudio2api setup --remote <address> --renew` to resume renewal

The source computer keeps Chrome OAuth material and per-account renewal tokens in `runtime/remote-renewals.json`. The server verifies the real identity in uploaded cookies and stores only the token digest in the account's `pairing-renewal.json`. Keep renewal files and tokens private; the server cannot renew independently of the source computer.

## API Usage

### OpenAI Compatible Interface

After starting the service, call OpenAI Chat Completions directly:

```bash
curl http://127.0.0.1:2048/v1/chat/completions \
  -H "Authorization: Bearer 123" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gemini-3.8-flash",
    "messages": [{"role": "user", "content": "Hello, world!"}],
    "stream": true
  }'
```

### Client Configuration Example

The Access page can generate client configuration, SDK/cURL examples, and endpoint details for the selected model. Examples follow the fixed channels below: models marked Build-only in the catalog use `/build/v1`, rather than hardcoding every client to `/v1`. Tools and media still require support in the live model catalog.

| Protocol | Base URL | API key |
| --- | --- | --- |
| OpenAI Chat / Responses | `http://127.0.0.1:2048/v1` | `PROXY_API_KEY` from `.env` |
| Anthropic Messages | `http://127.0.0.1:2048` | `PROXY_API_KEY` from `.env` |
| Gemini | `http://127.0.0.1:2048` | `PROXY_API_KEY` from `.env` |

OpenAI/Anthropic `/v1` is fixed to **Playground**. For **Build**, use `http://127.0.0.1:2048/build/v1` (Anthropic server URL: `http://127.0.0.1:2048/build`). Model lists and individual model queries are filtered by channel. Existing `-build` coding-assistant models also use `/build/v1`, with the catalog's `assistant_route` selecting the internal `assistant` channel. Ordinary models still use the legacy Build app proxy and never become assistants because of a suffix or retry. Fixed routes never cross channels because of quotas, structured output, model mappings or non-stream preferences. `UPSTREAM_CHANNELS` controls ordinary Playground/Build proxy models; `BUILD_CHAT_MODELS` controls the coding assistants independently. Unsupported Build capabilities do not fall back to Playground. `/v1beta` retains automatic routing.

Read model names from the matching channel's model endpoint or `GET /v1beta/models`. When `PROXY_API_KEY` is empty, only local pages can call the API from a browser; web clients and some desktop clients need a key. Separate multiple keys with commas; clients send any one of them, not the entire list. On the Settings page you can select which accounts handle each key's requests; keys without a binding can use every account. A request with the header `X-AIStudio-Account: <account>` is handled only by that account, written as the email shown on the Accounts page, and must still satisfy that key's account restrictions. If the account fails, its error is returned directly instead of switching accounts.

For Cherry Studio:

1. Open Cherry Studio settings
2. Add an OpenAI-compatible provider
3. Set the API host to `http://127.0.0.1:2048/v1`
4. Set the API key to `PROXY_API_KEY` from `.env`
5. Load models from `/v1/models`, or add `gemini-3.8-flash` and `gemini-3.5-flash-lite` manually

[Claude Code](https://github.com/anthropics/claude-code) uses the Anthropic endpoint. Subagents pick models by the fable, opus, sonnet, and haiku tiers; the variables below map them to AI Studio models. WebSearch runs on Google Search:

```powershell
$env:ANTHROPIC_BASE_URL = "http://127.0.0.1:2048"
$env:ANTHROPIC_API_KEY = "<PROXY_API_KEY>"
$env:ANTHROPIC_MODEL = "gemini-3.8-flash"
$env:ANTHROPIC_DEFAULT_FABLE_MODEL = "gemini-4-neon"
$env:ANTHROPIC_DEFAULT_OPUS_MODEL = "gemini-3.1-pro-preview"
$env:ANTHROPIC_DEFAULT_SONNET_MODEL = "gemini-3.8-flash"
$env:ANTHROPIC_DEFAULT_HAIKU_MODEL = "gemini-3.5-flash-lite"
```

[Codex](https://github.com/openai/codex) uses the Responses endpoint. Add a provider to `~/.codex/config.toml` and put `PROXY_API_KEY` in the `AISTUDIO2API_KEY` environment variable. Codex's `web_search` tool runs on Google Search:

```toml
model = "gemini-3.8-flash"
model_provider = "aistudio"

[model_providers.aistudio]
name = "AIStudio2API"
base_url = "http://127.0.0.1:2048/v1"
env_key = "AISTUDIO2API_KEY"
wire_api = "responses"
```

[omp](https://github.com/can1357/oh-my-pi) runs its `web_search` tool with the model of the `web` role. Add a Gemini provider that points to this service in omp's `models.yml` (`apiKey` is the name of the environment variable holding `PROXY_API_KEY`), then set the `web` role to that model in `config.yml`:

```yaml
# models.yml
providers:
  aistudio-gemini:
    baseUrl: http://127.0.0.1:2048/v1beta
    api: google-generative-ai
    apiKey: AISTUDIO2API_KEY
    models:
      - id: gemini-3.8-flash
```

```yaml
# config.yml
modelRoles:
  web: aistudio-gemini/gemini-3.8-flash
```

[Antigravity CLI](https://github.com/google-antigravity/antigravity-cli) (`agy`) uses the Gemini endpoint. Write `{"modelProvider": "gemini"}` to `~/.gemini/antigravity-cli/settings.json`, set the variables below, run `agy`, and pick the model with `/model` in agy:

```powershell
$env:GEMINI_API_KEY = "<PROXY_API_KEY>"
$env:GOOGLE_GEMINI_BASE_URL = "http://127.0.0.1:2048"
agy
```

Main endpoints:

| Capability | Endpoint |
| --- | --- |
| Models | `GET /v1/models`, `GET /v1/models/{model}`, `GET /v1beta/models`, `GET /v1beta/models/{model}` |
| OpenAI&nbsp;Chat | `POST /v1/chat/completions` |
| OpenAI&nbsp;Responses | `POST /v1/responses`, `POST /v1/responses/input_tokens`, `POST /v1/responses/compact`, `GET`/`DELETE /v1/responses/{id}`, `GET /v1/responses/{id}/input_items`, `POST /v1/responses/{id}/cancel` |
| Files | `POST /v1/files`, `GET /v1/files`, `GET /v1/files/{id}`, `GET /v1/files/{id}/content`, `DELETE /v1/files/{id}` (OpenAI and Anthropic formats); `POST /upload/v1beta/files`, `GET /v1beta/files`, `GET`/`DELETE /v1beta/files/{id}` |
| Anthropic | `POST /v1/messages`, `POST /v1/messages/count_tokens` |
| Gemini | `POST /v1beta/models/{model}:generateContent`, `:streamGenerateContent`, `:countTokens`; `POST`/`GET /v1beta/cachedContents`, `GET`/`PATCH`/`DELETE /v1beta/cachedContents/{id}` |
| Gemini Decision | `POST /v1beta/decisions` |
| Embeddings (Build) | `POST /build/v1/embeddings`, `POST /v1beta/models/{model}:embedContent`, `:batchEmbedContents` |
| Images | `POST /v1/images/generations`, `POST /v1/images/edits`, Imagen `POST /v1beta/models/{model}:predict` |
| Speech | `POST /v1/audio/speech`; voices `GET`/`POST /v1beta/voices`, `GET`/`DELETE /v1beta/voices/{id}` |
| Speech&nbsp;to&nbsp;text | `POST /v1/audio/transcriptions`, `POST /v1/audio/translations` |
| Music | All generation endpoints and `POST /v1/audio/speech` |
| Video | `POST /v1/videos`, `GET /v1/videos`, `GET`/`DELETE /v1/videos/{id}`, `GET /v1/videos/{id}/content` |
| Gemini&nbsp;Video | `POST /v1beta/models/{model}:predictLongRunning`, `GET /v1beta/operations/{id}` |
| Live | `GET /v1/live` |
| Robotics | `GET /v1/robotics/stream` |
| Gemini&nbsp;Live | `GET /ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent` |
| Live&nbsp;Interactions | `POST /v1beta/interactions`, `POST /v1beta/interactions/{id}/auth_tokens`, `DELETE /v1beta/interactions/{id}/auth_tokens/{token}`, `GET /v1beta/interactions/live` |

- `/v1/live` serves live conversation, live translation, live transcription, and live music
- Gemini Live and Live Interactions are for the Google Gen AI SDKs; Gemini Live also works under `v1alpha` and `v1`
- Live Interactions serves `gemini-live-1` and `gemini-live-duplex-1`; create the interaction with `store: false`, and `/v1beta/interactions/live` is a WebSocket

The Gemini `/v1beta` paths are also available under `/v1`, which Google Gen AI SDK 3.x uses by default. Requests to `/v1/models` and `/v1/files` that carry an `x-goog-api-key` header or a `key` parameter without `Authorization` get Gemini responses; all others get OpenAI responses.

All four generation APIs can enable Search, Image Search, URL Context, Code Execution, and Maps through their protocol fields. Request and event formats for Files, Transcribe, Live, and Robotics are documented in the [Google AI Studio protocol specification](docs/protocol.md).

Inline attachments in generation requests:

- They are uploaded to the generating account's Drive first; later requests carrying the same attachment go first to the account that already holds it and reference the uploaded file, and files idle for 1 hour are deleted
- If the account has not granted Drive access or has exceeded its storage quota, the original inline data is sent
- Images, audio, video, PDFs, and other inputs must be supported by the selected model
- Upload reusable attachments once through the Files API and reuse their file IDs

Attachment fields and encoding:

- Gemini attachments and video image inputs accept `inlineData` / `inline_data`, `fileData` / `file_data`, `mimeType` / `mime_type`, and `fileUri` / `file_uri`
- Base64 media data supports standard and URL-safe alphabets, padded and unpadded forms, and the `data:<MIME>;base64,` prefix; Markdown images in OpenAI assistant history also support URL-safe Base64 and CR/LF line breaks
- Inline GIFs, GIFs uploaded through video multipart requests, and GIFs uploaded through the Files API all take the first frame, draw it onto a white background at the original dimensions, and encode it as quality-92 JPEG

### TTS Speech Generation

TalkifyTTS and the Google Gen AI SDK can connect to `http://127.0.0.1:2048/v1beta/interactions`; the stable endpoint is `/v1/interactions`. Authenticate with `x-goog-api-key`. Both `gemini-3.8-flash-tts` and `gemini-3.8-flash-lite-tts` support single-speaker and multi-speaker synthesis.

```python
from google import genai

client = genai.Client(api_key="123", http_options={"base_url": "http://127.0.0.1:2048"})
stream = client.interactions.create(
    model="gemini-3.8-flash-tts",
    input="Hello, this is a test.",
    response_format={"type": "audio"},
    generation_config={"speech_config": [{"voice": "Kore"}]},
    stream=True,
)
for event in stream:
    if event.event_type == "step.delta" and event.delta.type == "audio":
        print(event.delta.data)
```

Streaming defaults to Base64-encoded 24 kHz, 16-bit little-endian mono PCM. Non-streaming defaults to a complete WAV file, available through `interaction.output_audio.data`. Set `response_format.mime_type` to `audio/l16` or `audio/wav` to select the format. See the [Interactions protocol](docs/protocol.md#gemini-interactions) for style annotations and multi-speaker input.

OpenAI `POST /v1/audio/speech` defaults to MP3 when `response_format` is omitted. The following example explicitly selects WAV and uses a matching output extension.

```bash
curl http://127.0.0.1:2048/v1/audio/speech \
  -H "Authorization: Bearer 123" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gemini-3.8-flash-tts",
    "input": "Hello, this is a test.",
    "voice": "Kore",
    "response_format": "wav"
  }' \
  --output speech.wav
```

Multi-speaker speech is available through Gemini `generateContent` with `multiSpeakerVoiceConfig`.

```bash
curl http://127.0.0.1:2048/v1beta/models/gemini-2.5-flash-preview-tts:generateContent \
  -H "x-goog-api-key: 123" \
  -H "Content-Type: application/json" \
  -d '{
    "contents": [{"parts": [{"text": "Joe: How are you?\nJane: I am fine, thanks!"}]}],
    "generationConfig": {
      "responseModalities": ["AUDIO"],
      "speechConfig": {
        "multiSpeakerVoiceConfig": {
          "speakerVoiceConfigs": [
            {"speaker": "Joe", "voiceConfig": {"prebuiltVoiceConfig": {"voiceName": "Kore"}}},
            {"speaker": "Jane", "voiceConfig": {"prebuiltVoiceConfig": {"voiceName": "Puck"}}}
          ]
        }
      }
    }
  }' --output speech.json
```

- Available voices are returned by `capability_options.voices` in the live model catalog
- Models with the `speech_metadata` capability, such as `gemini-3.8-flash-tts`, accept the same `Speaker: line` script; each text part can also set `speechMetadata.speaker` and `speechMetadata.style`, with `multiSpeakerVoiceConfig.mode` selecting `VERBATIM` or `CONVERSATIONAL`
- OpenAI `instructions` become the speech style on these models
- Custom voices (Voice Design): create one with `POST /v1beta/voices` and `{"voice":{"type":"prompted","display_name":"Old Sailor","prompted":{"input":"<voice description>"}}}`; the response carries a `voice_...` ID and a preview clip, and the ID works in the voice field of every protocol. The service picks the closest prebuilt voice for the description and sends the description as a speaking style. "New voice" on the playground speech page runs the same flow, with prompt improvement, remixing an existing voice and voice replication from a recording

### Image Generation (Nano Banana)

```bash
curl http://127.0.0.1:2048/v1/images/generations \
  -H "Authorization: Bearer 123" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gemini-nano-banana-2.1",
    "prompt": "A cute cat wearing a tiny hat",
    "n": 1,
    "size": "1024x1024"
  }'
```

- `size` is the output width and height, such as `768x512` or `2560x1440`: models supporting custom pixel dimensions receive `WIDTHxHEIGHT` directly when both sides are multiples of 64 (256–4096) and not superseded by a higher `quality`; otherwise the service generates at the closest aspect ratio and covering resolution, then scales
- When `size` is `auto` or omitted, `quality` `low`, `medium`, and `high` generate at 1K, 2K, and 4K; when both are omitted, the model's default resolution is used (2K for Nano Banana 3)
- `background` is `auto`, `opaque`, or `transparent`, for models that support choosing a background such as Nano Banana 3; use a transparent background with `png` or `webp` output
- `output_format` is `png` (default), `jpeg`, `webp`, `gif` (animated GIF with `frame_count` and `frame_duration_ms`, defaulting to `1K` when `size` and `quality` are omitted, falling back to single-frame GIF when the model returns one image), or `svg` (layered SVG vector output), and `complexity` sets the planning reasoning effort
- `/v1/images/edits` and the Responses `image_generation` tool take the same fields, and the native Gemini API uses `imageConfig` (`aspectRatio`, `imageSize`, `background`, `task`, `imageOutputOptions`) and `responseFormat.image.mimeType` (`IMAGE_JPEG`, `IMAGE_PNG`)

### Video Generation

```bash
curl http://127.0.0.1:2048/v1/videos \
  -H "Authorization: Bearer 123" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gemini-omni-1.2-flash",
    "prompt": "A drone flying over a forest"
  }'
```

After creating the task, poll `GET /v1/videos/{id}` and download the result from `GET /v1/videos/{id}/content`; video-capable Omni models such as `gemini-omni-1.2-flash` also create tasks through `:predictLongRunning`.

The Veo-specific implementation has been removed. Unfinished Veo tasks from before the upgrade cannot continue or resume. Records with an already-bound output file remain readable while that file and its account are available. Video endpoints remain, but require a model with current Omni video-output capabilities.

### Decisions (Gemini Decision)

```bash
curl http://127.0.0.1:2048/v1beta/decisions \
  -H "x-goog-api-key: 123" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gemini-decision-1",
    "input": "I was charged twice for my order.",
    "questions": {
      "is_refund": {"type": "noul", "instructions": "Is the customer asking for money back?"},
      "department": {
        "type": "choice",
        "instructions": "Which department should handle this request?",
        "criteria": {"billing": "Payments and refunds.", "shipping": "Delivery and tracking.", "other": ""}
      }
    }
  }'
```

- You name the keys of `questions`, and answers come back under the same keys; every answer includes `confidence`
- `noul`: returns the probability `noul` that the statement holds, with optional `true_description` and `false_description` in `criteria`
- `choice`: takes option IDs mapped to descriptions in `criteria` and returns `choice` plus `probabilities` for every option
- `score`: takes level descriptions from low to high in `criteria` and returns the expected level `score`, per-level `probabilities`, and `legend`
- `input` accepts a string or Interactions content blocks; images, audio, video, and PDF use `data` (Base64) or `uri` (an HTTPS URL or a file from this service's Files API) with `mime_type`, and video can also be a YouTube URL
- The Google Gen AI SDK calls it through `client.decisions.create`

`gemini-decision-1` is hidden on the AI Studio website: choosing it in the official Playground only shows sample apps and doesn't open a chat. This service can use it directly and logs a reminder in the runtime log for every request.

## Models

The model catalog follows AI Studio updates; clients read the current values from `/v1/models` or `/v1beta/models`. The table below lists common catalog models; runtime results are authoritative for model IDs and limits:

| Model ID | Name | Type | Input | Output |
| --- | --- | --- | ---: | ---: |
| `gemini-4-hydrogen` | Gemini 4 Hydrogen | Text | 1048576 | 32768 |
| `gemini-4-carbon` | Gemini 4 Carbon | Text | 1048576 | 32768 |
| `gemini-4-neon` | Gemini 4 Neon | Text | 1048576 | 32768 |
| `gemini-3.8-flash` | Gemini 3.8 Flash | Text | 1048576 | 65536 |
| `gemini-3.5-flash-lite` | Gemini 3.5 Flash Lite | Text | 1048576 | 65536 |
| `gemma-4-31b-it` | Gemma 4 31B IT | Text | 262144 | 32768 |
| `gemini-omni-1.2-flash` | Gemini Omni 1.2 Flash | Text, video | 131072 | 65536 |
| `deep-research-preview-04-2026` | Deep Research Preview | Research | 1048576 | 65536 |
| `deep-research-max-preview-04-2026` | Deep Research Max Preview | Research | 1048576 | 65536 |
| `gemini-decision-2` | Gemini Decision 2 | Decision | 262144 | 1 |
| `gemini-decision-1` | Gemini Decision 1 | Decision | 262144 | 1 |
| `gemini-nano-banana-2.1` | Nano Banana 2.1 | Image | 65536 | 65536 |
| `gemini-3.1-flash-lite-image` | Nano Banana 2 Lite | Image | 65536 | 65536 |
| `gemini-3-pro-image` | Nano Banana Pro | Image | 131072 | 32768 |
| `gemini-3.8-flash-tts` | Gemini 3.8 Flash TTS | Speech | 8192 | 16384 |
| `gemini-3.8-flash-lite-tts` | Gemini 3.8 Flash Lite TTS | Speech | 8192 | 16384 |
| `gemini-transcribe-1` | Gemini Transcribe 1 | Transcription | 1048576 | 262144 |
| `gemini-3.5-transcribe` | Gemini 3.5 Transcribe | Transcription | 98304 | 32768 |
| `lyria-4` | Lyria 4 | Music | 1048576 | 65536 |
| `gemini-live-1` | Gemini Live 1 | Live | 131072 | 65536 |
| `gemini-live-duplex-1` | Gemini Live Duplex 1 | Live | 1048576 | 65536 |
| `gemini-3.8-live` | Gemini 3.8 Live | Live | 131072 | 65536 |
| `gemini-transcribe-live-1` | Gemini Transcribe Live 1 | Live transcription | 32768 | 8192 |
| `gemini-3.5-live-translate-preview` | Gemini 3.5 Live Translate Preview | Live translation | 16384 | 32768 |

The catalog also includes `-latest` aliases, Robotics-ER, the Gemini 3 series, earlier image, TTS, Live, and music models, `-search` variants of text and image models with Google Search turned on, and the Build channel's `-build` models. Models open only to paid API keys (such as Genie 4, `genie-4`) cannot be called by this service; the admin model catalog marks them "Paid API key only" and the public catalog does not list them.

Public endpoints implement `generateContent`, `countTokens`, `embedContent`, `batchEmbedContents`, `predictLongRunning`, and `createDecision` (`/v1beta/decisions`); `bidiGenerateContent` models are called through `/v1/live` or the standard Live endpoint, and `bidiGenerateMusic` models through `/v1/live`. Public model endpoints aggregate models whose methods this service can expose from live account catalogs, filter by the endpoint's channel, and project local mappings, search aliases, and optional anti-truncation aliases. The management catalog keeps the real upstream models and marks unsupported models with `unavailable`. Scheduling uses explicit model ID, method, and capability fields plus current account runtime state.

Models that no enabled account's subscription covers (such as models open only to Google AI Ultra) are still listed without `channels`, and calls return 403 naming the required subscription. With `AUTO_CONTINUATION` enabled, models with the `output_continuation` capability (such as Gemini 4 Argon) accept an output limit up to `input_token_limit`, as on the official site, and use `input_token_limit` when the request sets no output limit; beyond `OUTPUT_CONTINUATION_STEP` tokens (32768 by default) the response continues automatically in multiple rounds and is returned as one response. Disabling the option uses the model's single-round limit and prevents further rounds. Model names accept a thinking suffix such as `gemini-4-argon(low)`: the value in parentheses is `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `extra_high`, `max`, `auto`, or a thinking budget in tokens, and it overrides thinking parameters in the request body. Model names fixed in a client can be mapped to catalog models with `MODEL_MAPPING`, for example `MODEL_MAPPING=claude-haiku-5-5:gemini-3.8-flash`; each alias is listed in the model catalog with the fields of its target.

With `ANTI_TRUNCATION=true`, public catalogs list both ordinary models and `抗截断-<model>` variants, retaining model mappings, thinking suffixes, and search aliases. General text generation carries answer text through an internal function without adding model capabilities. Models that actually use the upstream Interaction/Agent execution path still reject this function transport; this does not mean that the public Interactions protocol is entirely unsupported.

Token counting, embeddings, Imagen, images, speech, transcription/translation, video tasks, Live/Robotics, and explicit caches validate the prefix and resolve it as an alias of the base model. Their native vector, media, and structured formats are preserved without forcing a text function. Disabling the option hides the variants and rejects prefixed new requests at all these entry points. Ordinary model requests are unchanged.

Anti-truncation's normal view converts the internal transport function back into answer text. Public response `model` / `modelVersion` fields use the base model name without exposing internal tool names. This response/display transformation does not rewrite the client request, real model catalog, or audit `requested_model`. Usage views remove only one reserved prefix, preserving `models/` and model suffixes. Tool statistics accumulate actual observed calls, which may be zero or multiple calls; enabling anti-truncation does not force a count of one.

Models with the `output_continuation` capability, including Gemini 4 Hydrogen, Carbon, and Neon, continue in rounds when `AUTO_CONTINUATION=true`, with 32768 tokens per round by default. `OUTPUT_CONTINUATION_STEP` adjusts that per-round limit in Settings; total output remains bounded by the model's `input_token_limit` and the request budget.

## Project Architecture

```text
AIStudio2API/
├── cmd/aistudio2api/        # Program entry point and Windows resources
├── internal/
│   ├── app/                 # Commands, management listener, data-plane lifecycle, and scheduling
│   ├── config/              # Reading and validating .env settings
│   ├── setup/               # Account import and isolated-login CLI
│   ├── aistudio/            # AI Studio protocol, authentication, models, and media
│   ├── api/                 # OpenAI, Responses, Anthropic, and Gemini adapters
│   ├── imagecodec/          # JPEG decoding, CatmullRom scaling, PNG and libwebp WebP encoding
│   ├── resample/            # Kaiser-window sinc polyphase resampling for speech PCM
│   ├── waa/                 # SpiderMonkey WAA runtime
│   ├── camoufoxnative/      # Camoufox BiDi, login, and WAA workers
│   ├── chromeauth/          # Windows Chrome and DBSC import
│   ├── proxydial/           # Dialing and relaying through global and per-account proxies
│   ├── sqlitedb/            # SQLite opening, schema synchronization, and free-page reclamation
│   ├── requestdb/           # Request usage, rollups, and body ledger
│   ├── statedb/             # Terminal Responses / Interactions continuation state
│   ├── promptdb/            # API playground conversation storage
│   ├── pricing/             # Cost estimates on the usage page
│   ├── i18n/                # Translating service text into the UI language
│   ├── webui/               # Embedded frontend build
│   └── desktop/             # Desktop window and system tray
├── web/                     # Vue 3 and TypeScript frontend
│   └── src/
│       ├── playground/      # API playground
│       ├── components/      # Management UI components
│       └── locales/         # UI languages
├── docs/                    # Build, development, protocol, logging, and WAA docs
├── build/                   # App icon and per-platform packaging configuration
├── .github/workflows/       # Checks, five-platform builds, and Release publishing
├── .env.example             # Configuration template
├── Dockerfile               # Docker image
├── docker-compose.yml       # Docker Compose example
├── go.mod                   # Go module and dependencies
└── LICENSE
```

At runtime the program directory holds `.env`, `auth/` (account credentials), and `runtime/` (Camoufox, local databases, logs, and media files).

## Configuration

### Environment Variables

Copy and edit the environment file:

```bash
cp .env.example .env
```

Process environment variables override `.env` and lock their settings in the console. **`PROXY_API_KEY` is the only exception.** Explicitly changing or clearing it in Settings writes `PROXY_API_KEY_WEB_OVERRIDE=true` to the local `.env`. The saved value, even an empty one, takes precedence across restarts; remove the marker and restart the manager to use the injected key again. An unrelated save does not opt into this override. Clearing the last key disables key authentication for the public APIs; keep a key configured on network-accessible deployments. The key list and effective account bindings take effect together for new requests. If `API_KEY_ACCOUNTS` or administrator credentials are supplied by the environment, they remain read-only.

Apart from the override marker, saving settings writes only values that differ from the defaults to `.env`, preserving existing file values for environment-managed settings. Invalid ordinary settings use their defaults and are listed at the top of the console and in the log. Invalid `API_KEY_ACCOUNTS` syntax or duplicate entries for a configured key reject loading and saving instead of falling back to unrestricted account access. Back up configuration before upgrading: an uncommented `.env` containing the old full set of keys may be compacted when loaded, not only when Save is clicked.

The table lists program defaults when settings are omitted. `.env.example` explicitly selects Playground only and disables Build non-stream preference, assistant-prefix rewriting, and automatic output continuation; enable them as needed.

| Variable | Default | Purpose |
| --- | --- | --- |
| `AISTUDIO_AUTH_STATES` | `auth` | Account file, directory, or comma-separated paths |
| `LISTEN_ADDR` | `127.0.0.1:2048` | Management UI and API listen address |
| `PREVIEW_LISTEN_ADDR` | `127.0.0.1:2050` | Listen address for HTML previews in the API playground, on a port different from `LISTEN_ADDR`; when it cannot be bound, a free port on the same host is used; the page opens previews at the current host name with the port in use |
| `PROXY_API_KEY` | empty | Public API keys, comma-separated; saving in Settings applies immediately without restart |
| `API_KEY_ACCOUNTS` | empty | Accounts each key may use, written as `key:account\|account`; keys not listed can use every account. You can also tick accounts per key on the Settings page; takes effect when saved |
| `AUTO_START` | `false` | Start the generation service when the manager starts |
| `HIDE_DOCK_ICON` | `false` | On the macOS desktop app, show the icon only in the menu bar instead of the Dock; the service keeps running after the window closes |
| `REQUEST_BODY_LOG` | `false` | Store public API request and response bodies, each truncated to 64 KiB, keeping the latest 1000 |
| `LOG_FILE` | `true` | Also write service logs to `runtime/logs/`, rotating at 10 MB per file |
| `LOG_MAX_TOTAL_MB` | `500` | Total size limit of the log directory; the oldest files are removed beyond it; at least 20 |
| `ADMIN_AUTH_ENABLED` | `false` | Enable username/password login for the console |
| `ADMIN_USERNAME` | `admin` | Administrator username |
| `ADMIN_PASSWORD` | empty | Administrator password, required when login is enabled |
| `PROXY` | empty | HTTP, HTTPS, or SOCKS5 proxy used by Chrome import, login, and accounts without an override; separate several proxies with commas to form a proxy pool; when empty, the system proxy is used and changes to it are picked up automatically |
| `INIT_TIMEOUT` | `2m` | Per-account WAA initialization timeout |
| `REQUEST_TIMEOUT` | `30m` | Maximum continuous upstream inactivity, including the wait from request start to first data; each upstream data arrival resets it, with no total duration limit while data continues |
| `WARM_WORKER_LIMIT` | `0` | Resident warm accounts; 0 starts on demand and releases all Workers after 30 idle seconds |
| `MAX_ACTIVE_WORKERS` | `1` | Active Worker limit |
| `WARM_STARTUP_CONCURRENCY` | `1` | Concurrent Worker cold starts, for both backends; resident prewarming starts one at a time |
| `PER_ACCOUNT_CONCURRENCY` | `1` | Concurrent requests allowed per account |
| `ROUTING_STRATEGY` | `round-robin` | `round-robin` rotates accounts; `fill-first` reuses the first available account |
| `ACCOUNT_ORDER` | empty | Accounts `fill-first` uses in order, comma-separated; unlisted accounts follow in ID order. Also adjustable on the Settings page, applied on save |
| `MAX_ACCOUNT_SWITCHES` | `3` | Maximum switches per request after a non-quota failure such as 403, 5xx, or a first-event timeout; `0` disables these switches. Expired sessions and quota errors do not count toward this limit |
| `ACCOUNT_SWITCH_INTERVAL` | `off` | Minimum delay after a failed account before trying the next one: `off` or a positive integer in seconds. The wait happens before a cold worker starts, not again before it sends; disconnecting cancels the wait |
| `MAX_QUOTA_SWITCHES` | `off` | Separate limit on switches per request after quota exhaustion (429). `off` allows all remaining eligible accounts, `0` returns the first 429, and a positive integer caps switches before the last 429 is returned |
| `MAX_HIGH_DEMAND_SWITCHES` | `shared` | Account-switch limit per request after upstream 503 (high model demand): `shared` uses `MAX_ACCOUNT_SWITCHES`, `0` returns the 503 immediately, and a positive integer sets a separate limit |
| `UPSTREAM_CHANNELS` | `playground,build` | Retain fixed channel URLs; upstream has disabled generation through the legacy Build proxy, and its errors are returned unchanged |
| `MODEL_MAPPING` | empty | Client model names mapped to catalog models, each item `alias:model ID`, comma separated |
| `MODEL_CHANNELS` | empty | Limit a model to one channel, each item `model ID:playground` or `model ID:build`; also selectable in model details on the Model catalog page, applied on save |
| `MODEL_ACCOUNTS` | empty | Accounts a model may use, each item `model ID:account\|account`; models not listed can use every account. Also selectable in model details on the Model catalog page, applied on save |
| `MODEL_GROUPS` | empty | Ordered model groups, each item `group:model ID\|model ID`, comma-separated. Group names are public models; try available members in order on the current account before switching accounts, and record the actual response model. Applied on save |
| `HIDE_MODELS` | empty | Comma-separated model IDs to omit from public catalogs and reject on request. They remain visible in the management catalog, where visibility can be toggled per model; applied on save |
| `GENERATE_CONTENT_ACCOUNTS` | empty | Comma-separated account IDs that route models Google moved to the task API through `GenerateContent` instead. This differs from AI Studio and may trigger Google's risk controls; applied on save |
| `BUILD_NATIVE_NONSTREAM` | `true` (`false` in `.env.example`) | Prefer native Build unary calls for automatically routed non-streaming requests; fixed URL routing takes priority |
| `BUILD_CHAT_MODELS` | `true` | Offer `-build` chat models; disabling hides them from public catalogs and rejects their requests with 404, without affecting the regular Build proxy. Applied on save |
| `BUILD_CHAT_PROTOCOL` | `auto` | Upstream protocol for the `-build` chat models: `auto` follows flag `45831005` in the account's page bootstrap data, `agency` always uses the new `StreamRunAgentTask`, `legacy` always uses the old `CodeAssistantOffline`; applied to the next request after saving |
| `BUILD_CHAT_ACCOUNTS` | empty | Comma-separated accounts dedicated to `-build` chat models. When the list includes existing pool accounts and Build chat models are enabled, automatic routing reserves them for `-build` models and excludes them from other models, intersecting model/API key account bindings. Explicit accounts, bound files, and operations without a model are unaffected; applied on save |
| `NONSTREAM_KEEPALIVE` | `true` | When a non-streaming request waits longer than 10 seconds, return 200 first and write a newline every 10 seconds until the JSON body, so reverse proxies such as Cloudflare keep the connection open; errors after that point come back as the protocol error body |
| `FAKE_STREAM` | `false` | Streaming requests get the full result as a non-streaming generation, retry on another account if it fails midway, then stream it in the protocol format; heartbeats continue while waiting |
| `OUTPUT_CONTINUATION_STEP` | `32768` | Maximum output tokens per round for models with automatic output continuation, 1 to 1048576; the default matches AI Studio |
| `YOUTUBE_LINKS` | `false` | Send YouTube links in user message text to the model as video and remove them from the text |
| `FILE_SHARING` | `false` | Allow uploaded files and generated videos to be set to "Anyone with the link can view" |
| `FILE_SHARING_UPLOADS` | `true` | With `FILE_SHARING=true`, also share uploads that do not set `share` |
| `FILE_SHARING_VIDEOS` | `true` | With `FILE_SHARING=true`, also share the result of video jobs that do not set `share` |
| `STRIP_THOUGHT_SIGNATURES` | `false` | Remove thought signatures from conversation history before sending upstream |
| `SEARCH_MODEL_ALIASES` | `true` | Offer `-search` variants of search-capable models; requests using these variants enable Google Search, and each one counts toward the daily search limit of the account |
| `DISCOVER_HIDDEN_MODELS` | `false` | When syncing account model catalogs, find models that AI Studio hasn't made public yet and add them to the catalog |
| `GOOGLE_SEARCH` | `false` | Enable Google Search for OpenAI, Anthropic, Gemini, and Interactions generation requests, including ordinary model IDs and requests with function tools; Google limits searches per account per day (commonly 100), and every request counts even when the model does not actually search |
| `ANTI_TRUNCATION` | `false` | Expose anti-truncation model variants; saving applies to subsequent catalogs and requests. Specialized endpoints resolve aliases only, while text generation uses function transport, independently of auto-continuation |
| `CONTINUATION_REWRITE` | `true` | Rewrite requests ending with an assistant message as continuation requests on models without native continuation; when off, every model receives them unchanged and an upstream rejection is returned as is |
| `AUTO_CONTINUATION` | `true` | Playground output continuation. Disabling immediately prevents further rounds, even on explicit upstream continuation or output-limit signals. Already-sent rounds and assistant-prefix rewriting are unaffected |
| `CONTINUATION_PROMPT` | built-in English sentence | Prompt written into the system instruction together with the trailing assistant message when rewriting; when set empty, the trailing assistant message is sent as a user message |
| `THINKING_GUARD` | `false` | Independent guidance for thinking-capable text generation: keep reasoning brief and abstract, cap effort at `low` or legacy budgets at 1024 tokens without raising lower settings. Non-text requests stay unchanged. Applies to new requests on save; does not guarantee avoiding upstream filters |
| `USER_MESSAGE_REWRITE` | `off` | Rewrite Chinese user text in text-generation requests to Traditional or Martian Chinese without changing assistant history, thought parts, media, or function arguments/results; append a default Simplified Chinese reply instruction unless the user explicitly requests another language. `off`, `traditional`, or `martian`; applies to new requests on save |
| `SILLYTAVERN_API_KEYS` | empty | Comma-separated local API keys that scope only `THINKING_GUARD` and `USER_MESSAGE_REWRITE`. If empty or none of the keys match current keys, these options are not restricted by key. Applied on save |
| `FIRST_EVENT_HEDGE` | `off` | When a request has no first token for a while, send a backup request on an idle account (another account first, otherwise a free slot on the same account); the first to answer continues and the other is cancelled. `auto` waits for the p95 of each model and channel over the last 24 hours, and models with fewer than 20 requests are not hedged; a positive integer is the wait in seconds, and choosing Custom in settings fills in the recent p95 of the busiest model |
| `FIRST_EVENT_HEDGE_MODELS` | empty | Comma-separated model IDs that get backup requests when `FIRST_EVENT_HEDGE` is not `off`; empty selects models with `output_continuation`. Explicit saved IDs are retained; backup requests also count against account quota |
| `FIRST_EVENT_TIMEOUT` | `off` | Limit from account acquisition to the first upstream semantic event for each generation attempt; `off` or positive seconds. Cancels and switches accounts, counting toward `MAX_ACCOUNT_SWITCHES` without cooling the account. Applies to new requests on save |
| `WAA_BACKEND` | `spidermonkey` | Run WAA in-process without a browser; `camoufox` remains optional, and legacy `go` is an alias for `spidermonkey` |
| `CAMOUFOX_HEADED` | `false` | Camoufox backend only: open visible worker windows for troubleshooting; falls back to headless with a log notice when no graphical display is available |
| `CAMOUFOX_BROWSER_MODE` | `isolated` | Camoufox backend only: one browser per account with `isolated`, or one shared browser with separate account contexts with `shared`; both support headed mode, and saving rebinds affected workers after their in-flight requests finish |
| `MEDIA_OUTPUT` | `inline` | How Chat Completions and Messages include generated images and audio: `inline` embeds a data URI; `url` saves the file under `runtime/media/`, named by its content, and links to it at `/media/<file>` on this service, a path that does not check the API key; when the directory exceeds 1 GiB, the least recently used files are deleted first |
| `CAMOUFOX_PATH` | empty | Custom Camoufox executable file or installation directory (empty uses the managed directory); takes precedence over `CAMOUFOX_VERSION`, takes effect after stopping and starting the generation service |
| `CAMOUFOX_VERSION` | empty | Browser release tag from `Mag1cFall/camoufox` to download into `runtime/camoufox-versions/<version>/` (empty uses the built-in version); takes effect after stopping and starting the generation service |
| `MEDIA_BASE_URL` | empty | Service address used in media URLs, such as `https://ai.example.com`; empty uses the address of each request and follows `X-Forwarded-Proto` and `X-Forwarded-Prefix` behind a reverse proxy |

The service loads all account metadata without creating resident workers by default. Saving the four capacity settings applies them to subsequent scheduling immediately. Startup concurrency limits both SpiderMonkey and Camoufox; lowering the peak limit closes extra idle workers, and raising the resident count prewarms more. Low-memory defaults do not overwrite saved user settings.

Both backends always use `temporary=true`; `TEMPORARY_CHAT` is no longer configurable and no extra Hello warmup generation is sent. A zero warm pool does not mean catalog startup or refresh creates no pages: temporary PageCatalog pages, reloads, and request Workers share the activity and startup budgets, with no extra page outside those limits when capacity is full.

- `FILE_SHARING`: shared files and videos include a `drive_link` (`driveLink` for Gemini) preview link in the result; a request sets `share=true/false` for a single upload or video job
- With `FILE_SHARING=false`, explicit `share=true` returns 400. When enabled, requests omitting `share` follow `FILE_SHARING_UPLOADS` or `FILE_SHARING_VIDEOS`. Sharing opens access through the Drive link; see the [Files and video protocols](docs/protocol.md) for permissions and failure handling.
- See the [Build channel](docs/build.md) for the two upstream protocols and continuation rules selected by `BUILD_CHAT_PROTOCOL`.

Google has moved `gemini-4` and other models to the task API on some accounts. By default, the service sends `CreateInteraction` background tasks for them, as AI Studio does. “Runtime & channels” in Settings marks migrated accounts. `GENERATE_CONTENT_ACCOUNTS` can select those accounts or preselect accounts that have not migrated yet.

Hedging applies only to `FIRST_EVENT_HEDGE_MODELS` and still requires idle Workers or free per-account slots. The default `0/1/1/1` budget does not launch extra browsers or exceed capacity for backup requests. Explicit saved request timeouts and both upstream channels are retained rather than removed as old defaults. API keys and their account bindings are hot-reloaded together on save. Removed or rotated keys no longer admit new requests, and already-admitted requests cannot expand their original account scope after key rotation or tighter bindings.

Usage records show both `requested_model` and `response_model`, preserving model-mapping traceability. The API key dimension uses only masked labels. Unauthorized requests do not display models, accounts, bodies or raw paths. Large log details render only while expanded; bodies are loaded explicitly and formatted views are released when collapsed. `REQUEST_BODY_LOG=false` remains the default.

Cost estimates use Gemini API and Vertex AI prices effective at the request time, long-context tiers, and collected modality tokens, image/song counts, or audio/video duration. Models without prices or required usage details are listed as unpriced, not treated as known to be free. Live models with context compression can rebuild an expired upstream connection using text conversation history while keeping the client connected; earlier audio and video are not replayed. See the [Live protocol](docs/protocol.md).

`FIRST_EVENT_TIMEOUT` stops at the first semantic event, not response headers, network bytes, or client heartbeats. It returns 504 when no account or switch remains without cooling the account, changing its state, or rebuilding the Worker. Background Responses, background Interactions, and `interaction_agent` targets are excluded; regular models routed through Interactions and foreground `-build` assistants are not excluded on that basis. Primary and hedge attempts have separate timers; choose a threshold above the hedge wait, allowing several minutes for slow thinking when needed. An earlier continuous-inactivity `REQUEST_TIMEOUT` ends the whole request instead of triggering a first-event account switch.

`AUTO_START` retries startup failures unrelated to account/configuration errors at intervals starting at 5 seconds and doubling to 5 minutes until a manual start or stop. Stripping historical thought signatures omits earlier reasoning attached to signatures. Turning off `DISCOVER_HIDDEN_MODELS` removes hidden entries immediately. Turning it on takes effect at the next normal account catalog sync (startup, the 24-hour refresh, or Refresh all); only models available to the account are added, and official entries take precedence once listed.

### Port Configuration

The console allows passwordless loopback access by default. For remote management:

- Set `ADMIN_AUTH_ENABLED=true`, configure the administrator username and password, and sign in on the separate `/login` page (saving in Settings takes effect immediately and keeps the current browser signed in)
- A session lasts 12 hours; with "Stay signed in for 30 days" checked it lasts 30 days and survives restarts
- Sign-out is supported; administrators share the instance's account pool, configuration, and logs

Public APIs use the separate `PROXY_API_KEY`.

Use an HTTPS reverse proxy that preserves `Host` and sets `X-Forwarded-Proto: https`. Console login settings saved from the Settings page take effect immediately (disabling login is only allowed from loopback). With console login disabled, the console accepts only direct access on the local machine, and forwarded requests carrying `X-Forwarded-For`, `X-Real-IP`, or `Forwarded` are rejected; a reverse proxy that adds none of these headers and rewrites `Host` to a local address (the default nginx `proxy_pass` configuration) cannot be told apart from local access, so enable console login for that setup.

The service can also run under a subpath and share a domain with other sites. For example, with nginx serving it at `https://example.com/ais/`, open the console at that address and include the subpath in client Base URLs (`https://example.com/ais/v1`):

```nginx
location /ais/ {
    proxy_pass http://127.0.0.1:2048/;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto https;
    proxy_set_header X-Forwarded-Prefix /ais;
    proxy_read_timeout 1h;
    client_max_body_size 0;
}
```

- The trailing `/` in `proxy_pass` makes nginx strip the subpath when forwarding
- `X-Forwarded-Prefix` is the subpath itself. Addresses returned to clients include it, such as Gemini SDK upload URLs, video download URLs, and media URLs
- `Upgrade` and `Connection` are needed for Live and the in-page sign-in window; `client_max_body_size` lifts the attachment limit (1 MB by default in nginx)
- Several instances can share one domain, each with its own sign-in and interface settings

HTML previews in the API playground run on a separate origin served at `PREVIEW_LISTEN_ADDR`, and the page opens them at the current host name with that port:

- When the console is opened from another computer, `PREVIEW_LISTEN_ADDR` listens on a reachable address like `LISTEN_ADDR`
- Behind a reverse proxy, also proxy the same port number on the same host name to `PREVIEW_LISTEN_ADDR`, for example `https://ai.example.com:2050` to local port `2050` when the console is `https://ai.example.com`

- **Management UI and APIs**: Default port `2048`
- **HTML previews**: Default port `2050`
- **Camoufox**: Local ports are allocated dynamically

## Advanced Features

### Proxy Configuration

HTTP, HTTPS, and SOCKS5 proxies are supported. For proxies that require authentication, include the credentials in the URL, for example `socks5://user:password@host:1080`:

1. Set the global proxy under Service Configuration. When it is empty, the system proxy is used: the `HTTPS_PROXY` environment variable first, then the Windows or macOS system proxy setting. The egress the running generation service actually uses is shown below the proxy field
2. The global proxy accepts several comma-separated proxies that form a proxy pool:
   - Each account without its own proxy is bound to the available proxy with the fewest accounts; the binding is stored in the account state and survives restarts
   - When a proxy has 3 consecutive network errors or fails the periodic check, its accounts move to another available proxy, and it takes part in assignment again once a check succeeds
   - Service Configuration lists each proxy with its status and account count, and each account card shows that account's egress
3. Edit an account to set an account-specific proxy
4. The account proxy is used for login, WAA, and business requests
5. For authenticated proxies, the program gives Camoufox a credential-free SOCKS5 relay on the loopback address; the credentials are not written to the browser profile. While the relay runs, other local processes can also use the proxy through it

### Account Management

"Add account" on the Accounts page offers these methods:

| Method | Account source | Notes |
| --- | --- | --- |
| Import from Chrome | Accounts signed in to Chrome on this computer | Several can be selected; available on Windows |
| Paste cookies | JSON exported by a cookie extension, a Cookie request header line, or a Netscape cookies.txt file | The account email is detected automatically |
| Import from an antidetect browser | Windows signed in to AI Studio in local antidetect browsers and Chromium | The browser needs remote debugging enabled |
| Sign in with browser | An isolated Camoufox window | Detects the email and authorizes Google Drive after login |
| Add remotely | Another computer that can sign in to Google | See `setup --remote` under [Commands](#commands) |

Adding accounts:

- Account proxy, locale, and time zone are under "More settings" in the dialog; locale and time zone left empty follow the location of the exit IP, or the locale and time zone of the server when the exit location cannot be looked up
- Adding and signing in again run as tasks on the server: you can leave the dialog right after submitting, the top of the Accounts page shows each task's current step, elapsed time, results, and failure reasons, and tasks keep running after the console is closed or reloaded
- Accounts are saved under the path configured by `AISTUDIO_AUTH_STATES` in `.env`; a saved account appears in the list right away, and its model count and tier show up once they are read in the background
- For everyday browsers such as Edge and Brave, export the cookies on aistudio.google.com with a cookie extension (such as Cookie-Editor) and paste them, or choose the cookie file
- Above the account list, each exit IP is shown with the number of accounts that reach Google through it; an exit IP shared by several accounts is highlighted in yellow, and an exit whose lookup failed is marked in red and shows the reason on hover

Sign in with browser:

- It opens a visible Camoufox window on this computer; when Google asks to verify your identity, confirm it in that window or on your phone
- When the server has no graphical display, or the console is opened from another computer or through a reverse proxy, Camoufox for "Sign in with browser" and "Sign in again" runs headless on the server and its screen appears in a full-screen sign-in window in the console, where you click, type, and paste; Cancel ends the sign-in
- The in-page sign-in window can be hidden and reopened from its task row; a reverse proxy must forward the WebSocket at `/api/login-view/`

Account actions depend on state. Click the state in an account row to set the account to Ready or Disabled:

| Account state | Available actions |
| --- | --- |
| `ready` | Edit, disable, refresh now, delete |
| `disabled` | Edit, set to Ready, delete |
| `cooldown` | Edit, set to Ready, disable, refresh now, delete |
| `auth_required` | Edit, set to Ready, disable, sign in again, refresh now, delete |
| `restricted` | Edit, set to Ready, disable, refresh now, delete |

- Setting an account to Ready enables a disabled account and clears the service restriction, the account-wide cooldown, and the sign-in required mark, while per-model cooldowns stay until they recover; if Google still rejects the account, the next request marks it again and switches to another account
- While a refresh, disable, enable, or save is in progress, the account row shows the current step and elapsed time (how many requests it is waiting for, reading the plan and models, checking verification), and Logs shows the same steps and the result

Reading the benefit tier and model catalog:

- Refresh all reads the benefit tier and model catalog of every enabled account immediately; it runs on the server and keeps going after the console is closed or reloaded, and reopening the console shows its progress and the queued accounts
- The service also reads them every 24 hours; when a request names a model missing from the catalog, the service reads one account's catalog first and then handles the request
- An account whose catalog has never been read shows an unknown tier and the reason for the last failed read; an account with an existing catalog keeps working when a read fails, and its row shows "Model sync failed" with the reason
- When a read reports that AI Studio does not support the current egress region, accounts with an existing catalog show that reason as well
- When a generation request reports an unsupported egress region, the account enters the “Region not supported” cooldown and the request moves to another account

Service restricted (`restricted`):

- An account enters this state and shows the reason with a link to the official page when Google restricts it from using AI Studio, it does not meet AI Studio's age requirements, or its Workspace has not enabled AI Studio
- Startup, scheduling, and background reads skip the account, and it is not renewed
- After completing verification on the AI Studio website, set the account state to Ready or click Refresh now to restore it: Refresh now loads the page once, and a successful read restores the account
- When importing from Chrome, cookies, or an antidetect browser, service-restricted accounts are marked with the reason and cannot be imported

### Authentication File Management

Authentication files are stored in `auth/` by default:

| Path | Contents |
| --- | --- |
| `auth/<Google email>/account.json` | Account email, proxy, locale, timezone, and enabled state |
| `auth/<Google email>/storage-state.json` | Google cookies and authentication renewal material |
| `auth/<Google email>/runtime-state.json` | Benefit tier, model eligibility, cooldowns, and resource ownership |
| `auth/<Google email>/pairing-renewal.json` | Server-side SHA-256 renewal-token digest and last renewal time |
| `auth/<Google email>/camoufox-cache/` | Web cache of that account's browser; can be deleted while the service is stopped |
| `auth/.camoufox-startup-cache/` | Browser startup cache shared by accounts per Camoufox version and locale; can be deleted while the service is stopped |
| `auth/.leases/<Google email>.lock` | Cross-process lease for the account directory |
| `[user cache]/AIStudio2API/runtime-leases/<Google email>.lock` | WAA Worker lease for that email on the current computer |

The lowercase Google email is the account directory, management UI identity, and log source. `.leases` coordinates account-directory access, while the runtime lease in the user cache allows one WAA Worker per email on the current computer.


## Documentation

- [Development and contribution](docs/development.md)
- [Google AI Studio protocol specification](docs/protocol.md)
- [Build channel](docs/build.md)
- [Runtime logging](docs/logging.md)
- [Reusable reverse-engineering development guide](docs/reverse-engineering.md)

## Important Notes

### About Camoufox

This project uses [Camoufox](https://camoufox.com/) to reduce automation detection. Camoufox is based on Firefox and changes lower-level browser behavior to retain a realistic device fingerprint.

Go handles encoding, scheduling, streaming decode, and public protocols. With `WAA_BACKEND=camoufox`, WAA-protected `GenerateContent` requests are sent by the account's fingerprinted Camoufox page, preserving the native Firefox TLS/HTTP2 stack, headers, cookies, and page fingerprint.

With `WAA_BACKEND=spidermonkey`, WAA runs in SpiderMonkey inside the service process, emulates the Firefox page environment from the account fingerprint, and sends requests with Firefox request headers; Camoufox is neither downloaded nor started at runtime. Browser login on the Accounts page still uses Camoufox and prepares it on first login.

### Limitations

- **Client-Managed History**: Clients submit complete conversation context for Chat, Anthropic, and Gemini requests
- **AI Studio History**: Playground pages use temporary chats. Existing `-build` coding assistants create and reuse a Build app per account and preserve conversations in trajectories. Deleting a local account does not delete its website app; manage those apps on the AI Studio website. This is separate from the legacy Build proxy whose generation is disabled
- **Continuation and Recovery**: Stored terminal Responses / Interactions nodes are written to `runtime/states.db`; retained `previous_response_id` / `previous_interaction_id` values can be queried and continued after restart. Unsaved, deleted, or evicted nodes cannot be restored. In-progress generation and account tasks are not restored; terminal persistence is not task resumption
- **Authentication Expiry**: Local Chrome imports retain OAuth material and need the source Windows computer for renewal. Remote instances use the foreground `setup --remote` renewal loop; resume it with `--renew` after restarting that computer. Reimport or sign in again when no renewal source is available. Ordinary Cookie import does not obtain Chrome OAuth material or device keys
- **Cookie Session Recovery**: Cookie-import accounts carrying `__Secure-1PSIDTS` without device binding rotate sessions automatically in the background on the SpiderMonkey backend. Browser-login and unbound cookie-import accounts attempt automatic recovery on expiry. Device-bound cookie copies expire within about 2 hours; sign in again on the Accounts page if recovery fails. This does not replace renewal from the remote account's original Chrome source

Before upgrading old databases, stop writes and take a consistent backup. Use temporary copies to verify the transactional migration from `states(seq,id,data)` to `nodes(seq,id,parent,data)`, continuation and parent deletion/eviction, and the request ledger's combined schema, explicit-column inserts, and aggregate rebuild. State migration preserves seq, IDs, and original Data bytes while extracting ParentID; invalid data or conflicts roll back. The related tests still require the native libraries. Deleting the old `bodies` table is existing behavior and does not migrate its bodies, so not all historical bodies are preserved; current `request_bodies` follow the existing retention policy. Starting the production instance is not a read-only check, and copying only an actively written SQLite main file can omit WAL data. Migration and rollback gates are described in [Development](docs/development.md).

## Contributing

Issues and Pull Requests are welcome!

On issue opening or reopening, the issue workflow limits ordinary contributors to 3 open issues at a time and automatically closes excess issues; OWNER, MEMBER, and COLLABORATOR roles are exempt. Prefer adding details to existing issues, and remove sensitive logs, cookies, keys, and database contents before submitting evidence.

## 📈 Star History

<a href="https://star-history.com/#Mag1cFall/AIStudio2API&Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=Mag1cFall/AIStudio2API&type=Date&theme=dark" />
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=Mag1cFall/AIStudio2API&type=Date" />
    <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=Mag1cFall/AIStudio2API&type=Date" />
  </picture>
</a>
