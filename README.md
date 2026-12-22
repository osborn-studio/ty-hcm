# HCM HCM · 01 组织与权限

从 [ty-hcm-tdd](ty-hcm-tdd/) 子目录进入工程。仓库原有 [docs/PRD](docs/PRD/) 原样保留。工程自己的 `docs/prd` 在子目录内，避免仅因大小写不同导致检出冲突。

## 开发入口

在仓库根执行 `Set-Location ty-hcm-tdd`。先阅读 [AGENTS.md](ty-hcm-tdd/AGENTS.md) 和 [Harness 清单](ty-hcm-tdd/.harness/manifest.json)，按任务加载约束。项目的 `src`、`docs`、`plans`、`.harness` 路径均从这里计算。Git 操作从仓库根进行，文件路径带上 `ty-hcm-tdd/`。前端提交工具的可选范围提示按仓库根的 `src` 推断，嵌套后可能不自动填入。遵循[中文提交规范](ty-hcm-tdd/.harness/constraints/COMMIT.md)。

| 入口 | 使用方式 |
| --- | --- |
| [服务端](ty-hcm-tdd/src/backend/) | 进入 `src/backend`，使用项目 Go 工具链和 PostgreSQL。构建命令为 `go build -mod=readonly ./...`，服务入口为 `./app/admin/service/cmd/server` |
| [管理端](ty-hcm-tdd/src/frontend/admin/vue-vben/) | 进入 `src/frontend/admin/vue-vben`，使用 pnpm 10.19.0。执行 `pnpm install --frozen-lockfile`，用 `pnpm build:antd` 构建或 `pnpm dev:antd` 开发 |
| [协议生成](ty-hcm-tdd/src/backend/scripts/generate.ps1) | 从后端目录按需运行项目脚本。脚本按自身路径定位，TypeScript 输出相对 API 目录寻址 |
| [任务索引](ty-hcm-tdd/plans/plan-list.md) | 查看交付的计划与任务卡。历史审批底稿、运行记录、截图和未交付任务保留在原项目，部分原始链接仅在原资料库可用 |

本分支没有运行库、登录凭据、环境覆盖或本机实例。受控环境需另行提供数据库连接 `PLAT_DSN` 及前后端一致的传输配置 `VITE_AES_KEY`，按已有项目流程准备隔离库及合法账号。选账模式使用 `PLAT_WORKSPACE=1` 和 `PLAT_BOOKS=1`，与独立目录模式互斥。合成单测和浏览器夹具仅供指定隔离测试使用，不可导入业务库。

本分支保留组织权限版配套需求、计划、实现和测试。内部验收记录未收录。文档描述的验证步骤需在独立环境复核。
