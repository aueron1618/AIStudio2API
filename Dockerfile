FROM --platform=$BUILDPLATFORM node:24.15.0-bookworm-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci
COPY web/ ./
RUN npx vp build

FROM --platform=$BUILDPLATFORM golang:1.27.4-bookworm AS build
ARG TARGETARCH
ARG VERSION=dev
ARG ZIG=0.16.0
ARG SPIDERMONKEY=v159.0-aistudio2api.7
ARG LIBWEBP=v1.6.0-aistudio2api.1
RUN apt-get update && apt-get install -y --no-install-recommends xz-utils && rm -rf /var/lib/apt/lists/* \
    && mkdir /opt/spidermonkey /opt/libwebp \
    && bash -euo pipefail -c '\
        (curl -fsSL "https://ziglang.org/download/$ZIG/zig-$(uname -m)-linux-$ZIG.tar.xz" | tar -xJ -C /opt && mv /opt/zig-* /opt/zig) & p1=$!; \
        (curl -fsSL "https://github.com/Mag1cFall/firefox/releases/download/$SPIDERMONKEY/spidermonkey-$SPIDERMONKEY-linux-$TARGETARCH.tar.gz" | tar -xz -C /opt/spidermonkey) & p2=$!; \
        (curl -fsSL "https://github.com/Mag1cFall/libwebp/releases/download/$LIBWEBP/libwebp-$LIBWEBP-linux-$TARGETARCH.tar.gz" | tar -xz -C /opt/libwebp) & p3=$!; \
        wait "$p1" && wait "$p2" && wait "$p3"'
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=web /src/internal/webui/dist internal/webui/dist
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/root/.cache/zig \
    target=$([ "$TARGETARCH" = arm64 ] && echo aarch64 || echo x86_64) \
    && CGO_ENABLED=1 GOOS=linux GOARCH=$TARGETARCH \
    CC="/opt/zig/zig cc -target $target-linux-musl" CXX="/opt/zig/zig c++ -target $target-linux-musl" \
    CGO_CPPFLAGS="-I/opt/spidermonkey/include -I/opt/libwebp/include" CGO_LDFLAGS="-L/opt/spidermonkey/lib -L/opt/libwebp/lib" \
    go build -mod=readonly -trimpath -tags netgo,osusergo \
    -ldflags="-s -w -X $(go list -m)/internal/app.version=${VERSION} -linkmode external -extldflags '-static -Wl,--strip-all -Wl,--gc-sections'" -o /out/aistudio2api ./cmd/aistudio2api

# Download on the build platform; select the browser archive for the target platform.
FROM --platform=$BUILDPLATFORM debian:bookworm-slim AS browser-download
ARG TARGETARCH
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl zstd tar \
    && rm -rf /var/lib/apt/lists/*
# Keep the bundled browser aligned with the version used by the Go downloader.
COPY internal/camoufoxnative/download.go /tmp/camoufox-download.go
# Install the published browser and Windows font archives without pruning either.
RUN set -eux; \
    case "$TARGETARCH" in \
        amd64) arch=x86_64 ;; \
        arm64) arch=arm64 ;; \
        *) echo "Unsupported Camoufox architecture: $TARGETARCH" >&2; exit 1 ;; \
    esac; \
    release_value() { sed -nE 's/^[[:blank:]]*((const|var)[[:blank:]]+)?'"$1"'[[:blank:]]*=[[:blank:]]*"([^"]+)"$/\3/p' /tmp/camoufox-download.go; }; \
    base_url="$(release_value camoufoxDownloadBaseURL)"; \
    version="$(release_value camoufoxRelease)"; \
    fonts_release="$(release_value camoufoxWinFontsRelease)"; \
    fonts_asset="$(release_value camoufoxWinFontsAsset)"; \
    fonts_sha256="$(release_value camoufoxWinFontsSHA256)"; \
    browser_sha256="$(sed -nE 's/^[[:blank:]]*"lin\.'"$arch"'":[[:blank:]]*"([0-9a-f]{64})",$/\1/p' /tmp/camoufox-download.go)"; \
    if [ -z "$base_url" ] || [ -z "$version" ] || [ -z "$fonts_release" ] || [ -z "$fonts_asset" ] || [ -z "$fonts_sha256" ] || [ -z "$browser_sha256" ]; then \
        echo "Missing Camoufox release metadata for $TARGETARCH" >&2; exit 1; \
    fi; \
    download() { curl --fail --location --retry 3 --connect-timeout 30 --max-time 1800 --output "$1" "$2"; }; \
    download /tmp/camoufox.tar.zst "$base_url/v$version/camoufox-$version-lin.$arch.tar.zst"; \
    download /tmp/camoufox-fonts.tar.zst "$base_url/$fonts_release/$fonts_asset"; \
    printf '%s  %s\n' "$browser_sha256" /tmp/camoufox.tar.zst "$fonts_sha256" /tmp/camoufox-fonts.tar.zst | sha256sum --strict --check -; \
    mkdir -p /opt/camoufox/fonts; \
    tar --zstd -xf /tmp/camoufox.tar.zst -C /opt/camoufox; \
    tar --zstd --skip-old-files -xf /tmp/camoufox-fonts.tar.zst -C /opt/camoufox/fonts; \
    test -f /opt/camoufox/camoufox-bin; \
    test -s /opt/camoufox/application.ini; \
    test -s /opt/camoufox/fontconfig/windows/fonts.conf; \
    test -s /opt/camoufox/fonts/groups.json; \
    test -s /opt/camoufox/fonts/TwemojiMozilla.ttf; \
    (cd /opt/camoufox && find fonts fontconfig/windows -type f -exec sha256sum -- {} + > fonts.sha256); \
    chmod 755 /opt/camoufox/camoufox-bin; \
    rm /tmp/camoufox.tar.zst /tmp/camoufox-fonts.tar.zst /tmp/camoufox-download.go

FROM debian:bookworm-slim AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates tzdata tini \
    libgtk-3-0 libasound2 libnss3 libdbus-glib-1-2 libxtst6 libxrandr2 libgbm1 libxkbcommon0 \
    libpango-1.0-0 libcairo2 libxcomposite1 libxdamage1 libxfixes3 libx11-xcb1 \
    xvfb libfontconfig1 libegl1 libgl1 libgl1-mesa-dri libglx-mesa0 \
    && rm -rf /var/lib/apt/lists/* /var/cache/apt/archives/* /usr/share/doc/* /usr/share/man/* /usr/share/info/*
COPY --from=browser-download /opt/camoufox /opt/camoufox
WORKDIR /data
ENV LISTEN_ADDR=0.0.0.0:2048 \
    PREVIEW_LISTEN_ADDR=0.0.0.0:2050 \
    CAMOUFOX_PATH=/opt/camoufox/camoufox-bin
EXPOSE 2048 2050
ENTRYPOINT ["/usr/bin/tini", "-s", "--"]
CMD ["aistudio2api", "-open-ui=false"]

FROM alpine:3.21 AS runtime-slim
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /data
ENV LISTEN_ADDR=0.0.0.0:2048 \
    PREVIEW_LISTEN_ADDR=0.0.0.0:2050
EXPOSE 2048 2050
CMD ["aistudio2api", "-open-ui=false"]

# CI reuses the versioned, statically linked Linux package for each architecture.
FROM runtime AS release
ARG TARGETARCH
COPY release/linux-$TARGETARCH/aistudio2api /usr/local/bin/aistudio2api

FROM runtime-slim AS release-slim
ARG TARGETARCH
COPY release/linux-$TARGETARCH/aistudio2api /usr/local/bin/aistudio2api

FROM runtime-slim AS slim
COPY --from=build /out/aistudio2api /usr/local/bin/aistudio2api

# Keep the browser-enabled source build as the default docker build target.
FROM runtime
COPY --from=build /out/aistudio2api /usr/local/bin/aistudio2api
