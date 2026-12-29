# 后端镜像：多阶段构建。编译阶段用官方 Go 工具链，运行阶段只带二进制和 ffmpeg。
# ffmpeg 用来给上传的视频抽封面、给 AI 分析抽关键帧。

FROM golang:1.26-bookworm AS build
# 国内网络可以 --build-arg GOPROXY=https://goproxy.cn,direct 加速
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=$GOPROXY
# 限制编译并行度：构建机内存有限时 go build 开满会拖垮整机
ENV GOFLAGS=-p=2
WORKDIR /src
# 先拷依赖清单，依赖不变时这一层走缓存
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
# 服务端不依赖 cgo（sqlite 只在测试里用），关掉后得到静态二进制，运行镜像不需要 libc 兼容层
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/e2e ./cmd/e2e

# 运行阶段用 alpine：apk 走 HTTP 的 CDN，不受代理证书影响；静态编译的 Go 程序不依赖 glibc
FROM alpine:3.21 AS runtime
# 国内网络可以 --build-arg APK_MIRROR=http://mirrors.tuna.tsinghua.edu.cn 加速
ARG APK_MIRROR=http://dl-cdn.alpinelinux.org
# 装运行依赖，并创建运行用户：不用 root，只能写自己的上传目录
RUN sed -i -E "s#https?://dl-cdn.alpinelinux.org#${APK_MIRROR}#g" /etc/apk/repositories \
 && apk add --no-cache ffmpeg ca-certificates tzdata curl \
 && addgroup -S -g 10001 app \
 && adduser -S -u 10001 -G app -h /app -s /sbin/nologin app
WORKDIR /app
COPY --from=build /out/server /out/migrate /out/e2e /app/
COPY configs/config.yaml /app/configs/config.yaml
COPY --from=build /src/cmd/e2e/testdata /app/e2e-testdata
RUN mkdir -p /app/uploads && chown -R app:app /app
USER app
EXPOSE 8081 9090
ENV CONFIG_PATH=/app/configs/config.yaml STORAGE_UPLOAD_DIR=/app/uploads
# 先停消息消费，再等在途请求结束；给 docker stop 的宽限期比应用内的关停超时略长
STOPSIGNAL SIGTERM
ENTRYPOINT ["/app/server"]
