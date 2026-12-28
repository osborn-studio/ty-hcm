# 756044 受控维护命令交接（G1、G2）

2026-12-27。工作区 `per-756044-review-b09b`，分支 `codex/per-756044-maint`，从 `origin/codex/per-756044` 的 `7c16c901` 新开。上一位停在审计，工作区无未提交改动，因此本次没有旧断点可复用，直接从 `7c16c901` 实现 G1、G2。未改 `data/migrations`、`data/ent/schema`，未启用真实数据迁移或真实写入。

## 已完成

- **G1（卡 0008）**：新增 `per-conversion-trial`（只读分企业转换试算，复用 `migrations.ReconcilePER`，输出既有 `PERTrial`）和 `per-conversion-transfer`（按已签逐件清单复用 `migrations.PERConversion.Transfer`、`PERFence`、`PERApproval`；在线输入只含公钥和签名，私钥不进入在线服务；默认只输出计划，`PLAT_PER_MAINT_EXECUTE=1` 才写；签名不匹配整单拒绝；中断重跑按原存档映射续做不重复迁）。命令文件各自独立：`per_conversion_trial_command.go`、`per_conversion_transfer_command.go`。
- **G2（卡 0019）**：新增 `per-key-reseal`（按企业、用途、旧钥版本先用 `SecretRepo.PendingCounts` 列出与退钥同口径的待重封和阻断数量；显式开关后分批调用既有 `Reseal`，支持 `batchSize`/`afterId` 续跑，每件单独提交）和 `per-key-retire`（先核登记退钥任务、准备人与核对人必须为不同自然人且不是历次重封准备人，再由既有 `Retire` 独占核验库内存量并执行备份回调；备份确认必须同范围且完整，未核完或库内未清一律拒绝）。命令文件：`per_key_reseal_command.go`、`per_key_retire_command.go`。
- **正式提供方对齐**：在 `data/per_material_job.go` 增加 `RegisteredRetire`，与到期清理线 `RegisteredSweep` 同一写法（`HandlerCodeHasPrefix("PER_")`、`EffectKey` 为 `用途/版本`、`State=READY`、按 ID 取唯一任务）。从 `codex/per-756044-b08p` 最新树（含 `ca285ac7` 正式装配材料用途计期和分块互斥）原样移入 `perstore.WithMaterialParts`，没有另写一套删除互斥。`perstore` 的装配集中在 `cmd/server/personnel_maint_secret.go` 的 `maintSecretRepo`，使用 `MaterialJobs{Retire: data.RegisteredRetire, WithParts: perstore.WithMaterialParts}`；待 b08p 合并时可直接把 `RegisteredRetire` 加入共享 `MaterialJobs` 装配，不要再加第二份提供方。
- **身份、分人和敏感信息**：`personnel_maint_login.go` 与配置命令同一套平台登录/选账/自然人绑定核验，口令只接受无回显管道，不进参数、文件、日志、历史或错误；自然人按 `HcmPersonBinding` 及 `HcmPerPerson` 合并别名归并比较；维护历史只写平台标识、范围、数量和依据引用。配置命令线 `codex/per-756044-cfg` 相关改动尚未推送，本线把共用身份入口集中在 `personnel_maint_login.go`，未改 cfg 的未推送文件；合并时如 cfg 定义同名函数，以同一套登录实现收敛即可。
- **命令分发与运维文档**：`main.go` 只增加一行 `dispatchMaintCommand` 接入，四个命令在各自文件和 `per_conversion_*`/`per_key_*` 分发；`recover.go` 的 `options` 接受四个命令名。操作说明放在设计文档同目录并已从设计 15.9 链接：[docs/dataflow/modules/PER-维护操作说明.md](docs/dataflow/modules/PER-维护操作说明.md)。

## 测试与验证

验证只用本机 55527 临时 PostgreSQL 17.11 集群（`plat_test`、`plat_dev`），测试结束即停止；未连接 55488、7789、7788、15432 或真实业务库。

- 编译出的程序完整流程：`TestPERMaintenanceCLIProcess` 覆盖正常（只读试算/默认不写/受控迁出/分批重封/独立核对退役）、中断重入（G1 第二件缺失重跑、G2 第二件密文损坏修复后重跑）、清单被改（签名不匹配零写入）、核账不符（库内未清和备份确认不完整均拒绝）、同一人自核（准备人即使备份已核也不能退役）。运行命令见下。
- 同进程隔离测试：`TestMaintConversionTrialReadOnly`、`TestMaintConversionTransferTamper`、`TestMaintConversionTransferResume`、`TestMaintKeyResealBatches`、`TestMaintKeyRetireGuards`、`TestMaintKeyRetireNeedsInlineClear`；数据包：`TestPER0019PendingCounts`、`TestPER0019RegisteredRetire`。
- 结果：UTC 与 Asia/Shanghai、`-race`、build、vet、make lint、方法检查结果见下方记录（待最终门禁回填）。
- 未做：真实数据迁移、真实生产备份/密钥设施核对、真实退钥调度、全量 `go test ./...`（按规矩只跑相关测试）、未改已验收的 HTTP 路由和生成物。

## 恢复与继续

工作区干净后先核对 `git log --oneline origin/codex/per-756044..HEAD`，代码提交为 `ab82f980`（正式提供方和盘点）与 `f4499bdf`（维护命令和测试），后续文档提交在本文末尾记录。继续开发先跑：

```sh
source ~/lina/.ty-hcm-dev/env.sh
cd src/backend
PLAT_TEST_DSN='postgres://per756044@127.0.0.1:<本机专库端口>/plat_test?sslmode=disable' \
  go test -mod=readonly -count=1 -v -run '^(TestMaint|TestPER0019(PendingCounts|RegisteredRetire))' \
  ./app/admin/service/cmd/server ./app/admin/service/internal/data
PLAT_MAINT_CLI_DSN='postgres://per756044@127.0.0.1:<本机专库端口>/plat_dev?sslmode=disable' PLAT_MAINT_CLI_RESET=1 \
  PLAT_TEST_DSN='postgres://per756044@127.0.0.1:<本机专库端口>/plat_test?sslmode=disable' \
  go test -mod=readonly -count=1 -v -run '^TestPERMaintenanceCLIProcess$' ./app/admin/service/cmd/server
```

CLI 测试会重置指定 `plat_dev` 的随机 `maint_*` 模式和 `public`，只能指向本轮临时专库；不要把 `PLAT_MAINT_CLI_RESET=1` 指向共享环境。

## 门禁记录

2026-12-27，本机临时 PostgreSQL 17.11 端口 55527，测试结束即停止；未使用其他端口或真实业务库。

- 编译：`go build -mod=readonly ./...` 退出 0，约 5.98 秒。
- 静态：`go vet -mod=readonly ./...` 退出 0，约 7.95 秒；`make lint`（`go vet` + `golangci-lint`）0 issues，约 36.8 秒。
- 方法检查：本线新增/改动 Go 文件 58 个方法 0 违规；按 `origin/main` 汇总本分支 703 个 Go 文件 4832 个方法 0 违规（`harness-check/check`）。
- 两时区：UTC 用 `tz-run`、Asia/Shanghai 用 `TZ=Asia/Shanghai`，均执行 `^(TestMaint|TestPERMaintenanceCLIProcess|TestPER0019(PendingCounts|RegisteredRetire))`，`cmd/server` 与 `data` 两包均退出 0、无跳过。UTC 耗时 35.45 秒 + 6.96 秒；Asia/Shanghai 耗时 30.79 秒 + 4.35 秒。
- 竞态：同组测试加 `-race`，`cmd/server` 64.22 秒、`data` 7.11 秒，均退出 0、无竞态告警。
- 编译程序完整流程 `TestPERMaintenanceCLIProcess` 五个场景均通过：正常、中断重入（含 G1 逐件和 G2 批次两个子场景）、清单被改、核账不符、同一人自核。
- 既有回归：`cmd/server` 的 `TestOptions|TestRecovery|TestRecover|TestBootstrap|TestPrepare` 77.58 秒退出 0；`data` 包原有 `^TestPER0019` 116.93 秒退出 0。`data/migrations` 的既有 `TestPER0008` 用例要求 55488 或 55647 端口白名单，本轮按规矩只用 55527，未运行，迁移源码未改。
- 门禁后仅补文档、卡 0008/0019 记录和本交接文件，未再改生产代码。临时库 55527 已停止并移除本轮临时数据目录。
