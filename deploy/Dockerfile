# 一份文件出三个镜像：app（后端）、web（页面文件加站内转发）、db（官方数据库镜像，只加一个用途标签）。在仓库根目录执行：
#   docker build -f deploy/Dockerfile --target app .
#   docker build -f deploy/Dockerfile --target web --build-arg VITE_AES_KEY=<16、24 或 32 字节> .
# 平时由 .github/workflows/hrm-container-check.yml 构建。哪些文件能进构建，见同目录的 Dockerfile.dockerignore。

# 基础镜像：版本写死，摘要锁定内容。2027-01-02 从 Docker 官方镜像仓库的公开接口查到，查法见 README.md。
# 换版本时标签和摘要要一起改。
ARG GO_IMAGE=golang:1.26.12-trixie@sha256:b2c8c53becd3d01a624909c470eb30447fd04bbdd6785b24dfc6ec9842f73045
ARG NODE_IMAGE=node:22.24.0-trixie-slim@sha256:45721e27b64d8e502e2f73c1662ecc4ec1e21da6c750402cbff7b508b4e42298
ARG CADDY_IMAGE=caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0
ARG RUN_IMAGE=alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf
# 结构指纹在 17.10、17.11 和 17.12 上核对过，不要换成别的大版本。
ARG DB_IMAGE=postgres:17.12-trixie@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57

# ---- 后端编译：在构建机的架构上交叉编译，不需要模拟器 ----
FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS gobuild
ARG TARGETOS TARGETARCH
# jsonv2：代码引用 encoding/json/v2，缺少这个开关会编译失败。
# GOTOOLCHAIN=local：不允许构建时另外下载工具链。
ENV GOWORK=off GOEXPERIMENT=jsonv2 CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /src/backend
COPY src/backend/go.mod src/backend/go.sum ./
RUN go mod download
COPY src/backend/ ./
# server 是常驻服务，provision 是装结构和开通企业的一次性命令。
# permit 在服务器上只用来清点目标库，签发要在保管私钥的电脑上做，私钥不能放到服务器。
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/ \
      ./app/admin/service/cmd/server \
      ./app/admin/service/cmd/provision \
      ./app/admin/service/cmd/permit

# ---- 前端构建：产物与架构无关 ----
FROM --platform=$BUILDPLATFORM ${NODE_IMAGE} AS webbuild
ENV CI=true NODE_OPTIONS=--max-old-space-size=6144
# 版本取自前端 package.json 的 packageManager。
RUN npm install --global --no-audit --no-fund pnpm@10.19.0
WORKDIR /src/web
COPY src/frontend/admin/vue-vben/ ./
# 先不跑依赖自带的安装脚本，再只对本仓库的内部包执行 stub。
RUN pnpm install --frozen-lockfile --ignore-scripts \
 && pnpm -r run stub --if-present
# 接口地址用 "/"，页面与接口同源，同一镜像可用于不同域名。
# VITE_AES_KEY 会写进公开的页面脚本，不是机密。它同时记在镜像标签里，部署脚本据此配好后端，不用人抄。
ARG VITE_AES_KEY
# 飞书客户端脚本的地址，写在工作流里，出处和核实日期也在那里。留空时，员工在飞书里只能用口令登录。
ARG VITE_FEISHU_SDK_URL=
ENV VITE_GLOB_API_URL=/ VITE_AES_KEY=$VITE_AES_KEY VITE_FEISHU_SDK_URL=$VITE_FEISHU_SDK_URL
# 不走根目录的 turbo：它会过滤环境变量，可能把 VITE_AES_KEY 丢掉。
# 名字后的三个点表示连同内部依赖包按顺序构建，少了会报 @vben-core/design 找不到入口。
RUN case "${#VITE_AES_KEY}" in 16|24|32) ;; *) echo "VITE_AES_KEY 必须是 16、24 或 32 字节" >&2; exit 1;; esac \
 && pnpm -F '@vben/web-antd...' run build \
 && test -s apps/admin/dist/index.html \
 && grep -rqF "$VITE_AES_KEY" apps/admin/dist \
 && { [ -z "$VITE_FEISHU_SDK_URL" ] || grep -rqF "$VITE_FEISHU_SDK_URL" apps/admin/dist; }

# ---- 静态页镜像 ----
FROM ${CADDY_IMAGE} AS web
# 只监听 8080，不需要低端口权限。官方文件带着这项能力，不去掉的话，在丢弃全部能力的容器里启动会被拒绝。
RUN setcap -r /usr/bin/caddy && test -z "$(getcap /usr/bin/caddy)"
COPY deploy/Caddyfile.web /etc/caddy/Caddyfile
# 构建时就校验一遍设置。地址是文档专用的示例地址，只在这一条命令里用。
RUN GATEWAY_PROXY_IP=192.0.2.1 caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
COPY --from=webbuild /src/web/apps/admin/dist/ /srv/
# 根文件系统只读，Caddy 的状态目录改到 /tmp。
ENV XDG_CONFIG_HOME=/tmp/config XDG_DATA_HOME=/tmp/data
USER 10001:10001
EXPOSE 8080
# 版本、结构指纹和登录传输密钥放在最后，只改它们时不用重新构建前面的部分。
ARG GIT_SHA=unknown
ARG SCHEMA_TREE=unknown
ARG VITE_AES_KEY
ARG VITE_FEISHU_SDK_URL=
LABEL org.opencontainers.image.revision=$GIT_SHA hrm.role=web hrm.schema-tree=$SCHEMA_TREE \
      hrm.login-key=$VITE_AES_KEY hrm.feishu-sdk=$VITE_FEISHU_SDK_URL

# ---- 后端镜像 ----
FROM ${RUN_IMAGE} AS app
# 证书用于访问飞书接口。时区数据已编进程序。
RUN apk add --no-cache ca-certificates \
 && addgroup -g 10001 hrm && adduser -D -H -u 10001 -G hrm hrm \
 && install -d -o 10001 -g 10001 -m 0700 /data/material /data/purge /receipts
COPY --from=gobuild /out/server /out/provision /out/permit /app/
USER 10001:10001
EXPOSE 7788
# 结构指纹：两版不同就说明数据库结构变了，更新和回滚脚本会拒绝自动切换。
ARG GIT_SHA=unknown
ARG SCHEMA_TREE=unknown
LABEL org.opencontainers.image.revision=$GIT_SHA hrm.role=app hrm.schema-tree=$SCHEMA_TREE
ENTRYPOINT ["/app/server"]

# ---- 数据库镜像：内容就是官方镜像，和另外两个一起打包，服务器不用再从外面下载 ----
FROM ${DB_IMAGE} AS db
LABEL hrm.role=db
