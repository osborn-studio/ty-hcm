# 0011 配置命令交接（供 0066 登记与后续验收）

- 分支：`codex/per-756044-cfg`，基线 `origin/codex/per-756044` 的 `7c16c901`。原分支未改动。
- 提交：
  - `aa9cfaf1` 接手基线：配置命令文件输入与平台登录骨架（承接上一位）。
  - `ed4e71d5` 密钥校验值初始化。
  - `84d4e8eb` 代码人事动作清单与部署目录核对。
  - `4707b3a9` 查看、差异脱敏、逐步候选人数、备齐检查、审批/作废/拒绝与操作说明。
  - `606fee47` 收敛校验/文档并首次入库本交接文件；验证记录与卡片进度见其后文档提交。
- 范围：只补服务端配置命令；没有页面、没有新增 HTTP、没有改表/列/已批准规则，真实写入仍关闭。

## 一、入口与动作清单（0066 需登记）

### 新增命令行入口（不是 HTTP 路由）

- `personnel-config`：`src/backend/app/admin/service/cmd/server/main.go` 的 `run` 与 `recover.go` 的 `options` 识别；入口实现为 `personnel_config_command.go` 调用 `internal/perconfig.RunFromEnv`，执行后立即退出，不注册监听端口。
- 输入文件由环境变量 `PLAT_PER_CONFIG_FILE` 指定，必须是本机私有普通文件（权限不含组和其他用户，建议 `0600`，最大 64 KiB），严格解码，拒绝未知字段、尾随值和动作混杂。
- 登录口令只从标准输入管道或私有普通文件读取一次，拒绝终端字符设备回显；口令不进入命令行参数、配置文件、日志或受理历史。
- 其他受控环境文件：`PLAT_PER_KEYS_FILE`（`init-key`）、`PLAT_SCOPE_CATALOG_FILE`（`catalog-check` 与现有平台授权）。

### 命令行动作与权限动作对应

| CLI 动作 | 对应权限动作 | 说明 |
| --- | --- | --- |
| `submit` | `per.config_load` | 从文件提交规则/资料草稿，复用 `SelfAccess.ConfigurePolicy` |
| `view` | `per.config_load` 或 `per.config_confirm` | 查看当前版、待核版、脱敏差异和审批规则按公司逐步候选人数 |
| `confirm` | `per.config_confirm` | 双人独立核对并启用 |
| `void` | `per.config_confirm` | 同日作废未采用旧版并启用同日起新版（必须指定 `decision.previous`） |
| `decline` | `per.config_confirm` | 拒绝待核版本，不改变生效版 |
| `check` | 配置人员或平台管理员 | 逐公司检查备齐情况，缺项写明公司、项目和规则键/表单 |
| `init-key` | 平台登录身份 | 初始化 `PLAT_PER_KEYS_FILE` 中缺失的密钥校验值，不回显密钥 |
| `catalog-check` | 平台登录身份 | 核对 `PLAT_SCOPE_CATALOG_FILE` 每份企业账套目录覆盖全部代码人事动作 |

- 未新增权限动作名称：准备和核对继续使用既有 `per.config_load`、`per.config_confirm`。`per.PersonnelActionNames()` 统一导出代码中全部人事动作（字段动作、固定目录动作和各表单审批/执行动作），供部署目录核对使用。
- **关于 0066 现有清单**：0066 的清单在第九批工作区 `src/backend/app/admin/service/internal/server/per_case_0066_test.go` 的 `actions66()`，当前基线（第 2 批分支）没有该文件；它是 HTTP RPC/路由清单，不是权限动作目录。本次配置命令不另造 HTTP 路由清单，也不复制 `actions66()`；0066 合并时按本文件上面的 CLI 入口、动作和 `per.PersonnelActionNames()` 核对即可。
- 旧的七个发布接口保持停用，继续由现有 `PLAT_PER_LEGACY_DISABLED=1` 闸门返回 409 `PER_LEGACY_DISABLED`（现有 `TestPER0018Disabled17` 覆盖），本次没有重启旧入口。

## 二、实现落点

- `cmd/server/personnel_config_command.go`：仅把数据库交给 `perconfig.RunFromEnv`，不记录文件路径、内容或登录名。
- `internal/perconfig/`：输入文件严格解码（`input.go`）、平台账号与选账核验（`login.go`）、各动作执行与 JSON 回执（`run.go`）、部署目录核对（`catalog.go`）。
- `internal/data/per_personnel_keys_init.go`：密钥校验值初始化，保留原密钥，只补齐缺失/全零校验值，错配/重复/宽权限文件整份拒绝。
- `internal/perstore/policy_describe.go`：复用现有 `parsePolicy` 暴露政策范围与审批节点，供查看和备齐检查使用，不写第二套解析。
- `internal/directory/personnel_config_inspect.go`：锁内查看、差异、授权判断和备齐检查；复用 `policySession` 身份链、企业锁、`policyStaffing` 人数判定与 `canConfigure` 授权。
- `internal/directory/personnel_config_display.go`：差异比较与脱敏（隐藏密钥、证件号、手机号及疑似号码）。
- `internal/directory/personnel_policy_dependencies.go`：把原 `configSteps` 的候选人计算抽成 `configStaffing`，同时返回逐步人数、经办人数、提醒和 `canEnable`；核准与查看共用同一判定。
- `internal/per/authority.go`、`internal/per/actions.go`、`internal/flow/personnel_nodes.go`：固定目录改为表驱动并导出全部人事动作名单。
- `internal/scopecatalog/all.go`：复用原校验导出整份部署目录。
- 操作说明：`docs/endpoints/modules/PER-config-operations.md`（业务口径）。接口文档与设计 c-config 已加链接。

## 三、验收项对应测试

| 验收项 | 自动化用例 |
| --- | --- |
| 严格文件解码、额外参数/字段/尾随拒绝、文件权限与口令输入 | `cmd/server` 的 `TestPERConfigOptions`、`TestPERConfigEntryGuard`；`perconfig` 的 `TestPERConfigFileStrict`、`TestPERConfigFilePermissions`、`TestPERConfigFileBadOperations`、`TestPERConfigFileGoodOperations`、`TestPERConfigPasswordStdin` |
| 准备/查看/核对/作废/拒绝从命令入口完整流程；密码不进历史，未核对的业务读不到 | `server` 的 `TestPERConfigCLITemplateLifecycle`、`TestPERConfigCLISameDayVoid`、`TestPERConfigCLIDecline`（业务规则状态经既有 HTTP `approvals/rules` 读取） |
| 自己核对自己被拒；只有登录权限不等于有核对权限；撤权/重放 | `TestPERConfigCLITemplateLifecycle`（自核拒绝、只有登录账号核对与查看被拒、同请求重放不新增命令）；既有的 `TestPER0011AuthenticatedPolicy`、`TestPER0012ConfigCapabilities` 回归 |
| 核对前显示差异且脱敏；审批规则按公司逐步人数；两人可办；人数不足/无替补仅提醒；某步无人拒绝启用 | `directory` 的 `TestPERConfigDisplayMask`、`TestPERConfigDiff`；`server` 的 `TestPERConfigCLIApprovalTwoPeople`、`TestPERConfigCLIApprovalFewPeople`、`TestPERConfigCLIApprovalEmptyStep` |
| 作废后当天可重来 | `TestPERConfigCLISameDayVoid`（同日连续两次换版，旧版均 VOIDED，当前版为第三版） |
| 缺资料时写明哪家公司的哪一项；配置后缺项消失；未指定公司时可推导 | `server` 的 `TestPERConfigCLICheckReadiness` |
| 密钥校验值初始化且不输出密钥、错配拒绝 | `data` 的 `TestPERConfigKeyCheckInit`、`TestPERConfigKeyCheckReject`；`cmd/server` 的 `TestPERConfigCommandEntry`；`server` 的 `TestPERConfigCLIKeyAndCatalog` |
| 代码里每个人事动作在部署目录有对应项 | `per` 的 `TestPERConfigActionList`；`perconfig` 的 `TestPERConfigCatalogComplete`、`TestPERConfigCatalogMissing`、`TestPERConfigCatalogEmpty`；`server` 的 `TestPERConfigCLIKeyAndCatalog` |
| 旧七个发布接口保持停用 | 既有 `TestPER0018Disabled17`（七个 publish 路由逐个返回 409 `PER_LEGACY_DISABLED`），本次回归通过 |
| 表/列/规则未改；原判定层复用收敛 | 未改 `data/migrations`、`data/ent/schema`；`policyStaffing/configStaffing` 共用，`DescribePolicy` 复用 `parsePolicy` |

## 四、验证记录

隔离 PostgreSQL `127.0.0.1:55524` 的 `plat_test` 数据库由本线自建、自跑、自停；只运行相关包，未跑全仓全量。

- UTC：`go test -mod=readonly -p=1 -count=1 -timeout=30m -run '^(TestPERConfig|TestPER0011|TestPER0018Disabled17)' ./app/admin/service/cmd/server ./app/admin/service/internal/data ./app/admin/service/internal/directory ./app/admin/service/internal/per ./app/admin/service/internal/perconfig ./app/admin/service/internal/perstore ./app/admin/service/internal/server`，退出 0，348 秒（server 319.441 秒）。
- Asia/Shanghai：同命令同包集合，退出 0，290 秒（server 269.211 秒）。
- 竞态：`go test -race -mod=readonly -p=1 -count=1 -timeout=30m -run '^(TestPERConfig|TestPER0011ConcurrentDecision|TestPER0012ConfigCapabilities|TestPER0012ConfigProjection)'` 同包集合，退出 0，252 秒（server 166.599 秒），无数据竞争。
- 静态检查：`go build -mod=readonly ./...` 退出 0；`go vet -mod=readonly ./...` 退出 0；`make lint` 退出 0、0 issues；方法检查按 `git diff --name-only --diff-filter=d origin/main HEAD -- 'src/backend/app/*.go' 'src/backend/pkg/*.go' | grep -vE '/ent/[a-z]|\.pb\.go|wire_gen' | harness-check/check` 为 0（全量 4851 个方法，本线变动文件 230 个方法）。
- 测试入口说明：配置步骤全部经 `perconfig.RunFromEnv`（与 `cmd/server` 的 `personnel-config` 入口同一函数，文件由 `PLAT_PER_CONFIG_FILE` 读取、口令由管道输入），业务读取经既有 HTTP `enterprise-personnel/approvals/rules`；测试未手插配置命令、规则、报到或查验记录。

## 五、未做和已知边界

- 不做页面、不开配置 HTTP、不改迁移/表/列、不改已批准业务规则，真实写入仍关闭。
- 备齐检查的粒度是“公司 + 规则/资料类别”：审批规则核对到表单，算薪/编制/岗位按公司是否存在有效核准版本判断，未逐门店逐工资组/岗位展开名册级完整性；岗位、容量等仍需在具体业务办理时按原规则再核对。
- 密钥初始化只补齐缺失校验值，不生成或轮换密钥，不实现密钥换版和退旧；匹配密钥首批不更换。
- `decline` 作为拒绝待核稿动作一并提供；`void` 只能按现有政策状态机做同日未采用版换版，已采用或跨日版本只能准备后继版本，不能直接作废。
- 0066 的 HTTP 路由清单仍是 `server/per_case_0066_test.go` 的 `actions66()`，没有在新分支复制；本文件第一节的 CLI 入口与动作待 0066 合并登记。
- 全仓所有既有测试、独立复测和批次验收不在本次范围；本次已回归配置命令相关 CLI/directory/perstore/per/data/server 用例及旧入口停用用例。
