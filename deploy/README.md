# 部署文件

这里是 OS HRM 的构建文件、服务器编排和脚本。人要按什么顺序做，看 `plans/203216/deploy/runbook.md`。

## 有哪些文件

| 文件 | 作用 | 在哪里用 |
| --- | --- | --- |
| `Dockerfile`、`Dockerfile.dockerignore`、`Caddyfile.web` | 构建三个镜像 | 只在 GitHub Actions |
| `check/` | 在临时机器上把整套安装走一遍 | 只在 GitHub Actions |
| `compose.yaml` | 三个常驻容器和一个一次性维护容器 | 服务器 |
| `compose.env.example`、`app.env.example`、`db.env.example` | 三份配置的样例 | 服务器，复制后填写 |
| `db-init.sh` | 数据库第一次启动时建库、建登录名 | 服务器，由数据库容器执行 |
| `load-images.sh` | 核对并导入镜像，给出后面要执行的整行命令 | 服务器 |
| `deploy.sh`、`rollback.sh` | 首次准备、启动、更新、换回上一版 | 服务器 |
| `trial.sh` | 试用站专用，每条命令都不用人输入，没有交互终端也能装 | 服务器，只用于试用站 |
| `trial-seed/` | 给试用站放虚构资料，打包时从 [plans/203216/trial](../plans/203216/trial/README.md) 取，不在这里另存 | 服务器，只用于试用站 |
| `feishu.sh` | `on` 由用户本人在终端里填飞书登录的几项，密钥不显示；`check` 说明登录失败是哪一项的问题；`off` 关闭 | 服务器 |
| `purge.sh` | 到期清除的启用和开关 | 服务器 |
| `backup.sh`、`restore.sh` | 备份、核对、恢复演练、启用旧备份 | 服务器 |
| `gateway.sh`、`hrm.caddy.template` | 在共用网关里放置或撤下 HRM 自己的一个站点文件 | 服务器 |
| `lib.sh` | 各脚本共用的检查 | 服务器，由其他脚本引用 |

## 怎样得到镜像

把要上线的代码做成快照提交，推到 `codex/hrm-container-check` 分支，`.github/workflows/hrm-container-check.yml` 会构建镜像，再在两台临时机器上走一遍：一台按手册逐条走正式站，一台用 `trial.sh` 走试用站。
全部通过后，运行页面上会有一份名为 `hrm-release-提交号` 的产物，保留 7 天。镜像不推到任何镜像仓库。

产物里有四个文件：

- `release.txt`：清单。包括提交号、结构指纹、有没有飞书脚本、三个镜像的名称和编号、大小，以及两个压缩包的校验值。
- `hrm-images.tar.zst`：三个镜像。
- `hrm-deploy.tar.gz`：服务器要用的编排、脚本和样例。
- `rehearsal.json`：这一版的结构演练结果，签发安装许可时用。

同一个镜像有两种编号，取决于服务器上 Docker 的存储方式。清单里两种都写了，`load-images.sh` 会自己认。

## 怎样查基础镜像的摘要

摘要来自 Docker 官方镜像仓库的公开接口，不需要登录，也不用下载镜像。以 `caddy` 的 `2.11.9-alpine` 为例：

```bash
name=caddy tag=2.11.9-alpine
token=$(curl -fsS "https://auth.docker.io/token?service=registry.docker.io&scope=repository:library/$name:pull" | jq -r .token)
curl -fsSI -H "Authorization: Bearer $token" \
  -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json' \
  "https://registry-1.docker.io/v2/library/$name/manifests/$tag" | grep -i docker-content-digest
```

第三方动作的提交号用 `gh api repos/所有者/仓库/commits/版本号 --jq .sha` 查。换版本时，版本号和摘要要一起改。
