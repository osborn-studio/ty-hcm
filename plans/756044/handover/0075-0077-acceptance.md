# 756044 第 4～6 批联合验收记录

**2026-12-28 隔离验收通过。** [0075](../tasks/0075-756044-task.md)、[0076](../tasks/0076-756044-task.md)、[0077](../tasks/0077-756044-task.md) 共用此记录，覆盖原卡 0023～0043。按[计划 v1.2](../../756044-20261224-plan.md#revision-v12)执行。真实写入仍关闭。

## 第一步 · 启动服务和逐口核对

[接口与字段索引](../../../docs/endpoints/modules/PER-entry-contract.md)收录初验表涉及的 73 个不同操作和后补 7 口，包含 3 个复用的平台及组织操作。下表的 120 和 127 是人员模块路由总数，统计范围不同。

| 版本与证据 | 环境和实际结果 |
| --- | --- |
| 初验 `e10eebf46536d9e7f7275f73b400a5baf7eae982`，本机 `/tmp/per-756044-apicheck.md` | UTC，独立 PostgreSQL 17（55524）和 admin 进程（55525），合成企业、人员、临时凭据和本地识别响应。真实 TCP 登录、发凭据、本人设密、回查 NORMAL 均为 200。进程和专库已停。按生成的 OpenAPI 3.0.3 核对 40 个原操作和 80 个增量操作，119 POST、1 GET，无路由 404/405。补齐必要参数后，119 个受保护操作均拒绝未登录请求，首次设密凭一次性凭据办理。 |
| 同版 [入职 HTTP 流程](0076-entry-http.md)与原卡核对 | 本机正式路由按不同账号走发单、激活、本人填写或代录确认、同名异人核实、逐件核验、送审、审批看证、报到、亲验和正式生效。本人、代录、改期三条主流程通过，回读工作、首段、工号与占用。另核资料更正、合拆、交接、未到与重开。正向业务部分由 HTTP 测试服务及合成前置执行。接口核对的 62 个顶层中 59 通过、3 失败、0 跳过，临时探针和交接材料不计入这 62 项。初验未通过。 |
| 合并后 `a2c22c06`，后端树 `1240aadf8c4bfaa4f5e9194b35053a41fcb18450` | [定向复验](0076-entry-http.md)累计 16 个顶层通过，含 6 个 TestPEREntryE2E、原账号续填、缺档返聘和装配。新增归属核实 1 口、原号核准 6 口后共 40 + 87 个操作。共享前缀下 52 条是其中一部分。修正原契约与共享前缀混计后通过。此版 API、OpenAPI、TS、Ent、Wire 重新生成无差异。 |

初验的三个失败是换卡提示、入职识别和改期识别前置。另有两条缺少正式入口的业务和交接时已知的取件 503。下表将五项阻断与其他改动分开列出。最终版没有重新启动独立 admin 进程逐口走查。下列用例均按最终全测的 `passed.tsv` 核对，定向结果不计入全测数字。

### 五项阻断的处理

| 原卡与初验问题 | 修复提交与复验行为 | 最终全测通过的用例 |
| --- | --- | --- |
| 0027 换卡差异误显示为不可用 | `d7e1c539`、`050f1313` 按有效机器任务取差异，异常须说明，人工核对另验单项依据 | `TestPER0027CardWorkerHints`、`TestPER0022MismatchDecision` |
| 0036 识别异常可无说明通过 | `d7e1c539`、`050f1313` 保留未变项差异，恢复声明后后台识别，不一致、看不清和过期不能直接通过 | `TestPER0036VerifyReading`、`TestPER0036ReadingBasis`、`TestPER0036VerifyWorkerHTTP`、`TestPER0036ReadingNameHTTP` |
| 0023 误开专号无法移交 | `11c4cf45`、`508ff2b9`、`07a29312` 接入暂停、收权、核对和复核移交。`94d83383`、`ce146b9a` 拦截封禁原号与结论覆盖，复验核对人绑定。经 `45691548` 合入 | `TestPER0023PauseHTTP`、`TestPER0023RestoreHTTP`、`TestPER0023TransferHTTP`、`TestPER0023TransferHoldHTTP`、`TestPER0023CheckerChangedHTTP`、`TestPER0023OwnedForm` |
| 0030 缺档返聘原号只可内部核准 | `fed55299`、`4060bf46` 接入原册证明、独立核对及回避，核准后沿原号发单到岗。经 `02942a6a` 合入 | `TestPER0030OldStaffSource`、`TestPER0030OldStaffGuards`、`TestPER0030OldStaffRegrant`、`TestPER0030NoFileRehire` |
| 0036 登记表和其他材料查看 503 | `c5d6921c`、`bc694686`、`54917e41`、`4394271f` 统一期限、授权和归单用途。经办可看并确认展示，换件使旧凭据失效，审批仅见核验结果，取附件返回 403。经 `bca94772` 合入 | `TestPER0036VerifyEntryMaterials`、`TestPER0036VerifyStaleMaterial`、`TestPER0036VerifyMaterialReplaced`、`TestPER0036AttachmentApproval` |

### 其他行为变化与回归

| 提交 | 变化 | 最终全测通过的用例 |
| --- | --- | --- |
| `31fbdb78`、`b95536c4` | 同主体同公司重复发单由 503 改为 409，按范围提示原单，日志动作固定为 IssuePersonnelEntry | `TestPER0033DuplicateIssueHTTP`、`TestPER0018RegisteredActions` |
| `80efd712`、`f353d4a8` | 旧稿换版封闭旧核对来源、保留接手重查依据，办结前核准劳务免占原因 | `TestPER0016ReopenedNames`、`TestPER0037LaborExemption` |
| `a16fe066`、`b5c20548`、`41c155a9` | 逐日重签按原登记补齐责任人，终止退席逐片核对凭据，送审前取消按解除在办的凭据计算原件期限 | `TestPER0065DailyOwner`、`TestPER0031MixedRelease`、`TestPER0043CancelledDraftDeadline`、`TestPER0043FilledReissue` |
| `8c47ffc0` | 改期用例按本机引擎准备识别任务，解决初验领取失败，保留过期重核断言 | `TestPER0041ExpiryRecheckHTTP` |

## 第二步 · 固定版本与全量

- 冻结提交 `fbe36471c42715826c3e91e61e6223cf52c6328e`，后端树 `863305981930f497cf517c7e38725418f220bcfe`，上一验收版 `e26e55d3`。从 `a2c22c06` 到冻结版只改测试和任务记录，业务代码未变。
- Mac arm64、UTC，临时 PostgreSQL 17.11 专库，server 四组与其余包分开执行，五路退出码均为 0，专库已停止并移除。2026-12-28 08:59:24 至 09:47:41 UTC，整轮用时 2897.17 秒。
- 发现 174 包，其中 59 个测试包、115 个无测试文件。4097 个顶层、3637 个子项，共 7734 项，失败、跳过、缺失、重复和错误均为 0，100% 通过。新增 1605 个顶层、349 个子项，迁移的 9 个旧顶层核对无误。指定 9/9，组合 120/120，共享路径 52/52，路径差异 0。迁移回归已包含在本轮。
- 本机证据在 `~/lina/.ty-hcm-dev/logs/frozen-fbe36471-atlcgdzq/`，结论与时间见 `conclusion.txt`、`summary.json`，分组结果与用例见 `group/result.json`、`group/names.tsv`、`passed.tsv`。

### 构建与方法

同一冻结提交，Go 1.25.7，UTC，`GOWORK=off`，`GOFLAGS="-p=3 -mod=readonly"`。在 `src/backend` 执行 `go build -mod=readonly ./...` 通过（3 秒）。`make lint` 依次执行 `go vet ./...` 和 `golangci-lint run ./...`，两项均通过（合计 24 秒），lint 0 项。仓库根按 `origin/main`（`e7e4ff4c`）对比 app、pkg 的非生成 Go 文件，运行 `~/lina/.ty-hcm-dev/harness-check/check`，14,851 个方法零违规。四项退出码均为 0。本机日志在 `/tmp/per-756044-fbe36471-checks.4jZMTBJs/`。

### 此前失败与处理

以下按各轮 `group/server-0*.log` 和 `group/rest.log` 中顶层失败行计数，子项、包和名单问题不重复计入。每次修复后重新执行整轮，仅冻结版用于签收。

| 未通过版本及日志目录 | 顶层失败 | 原因与处理 |
| --- | ---: | --- |
| `e10eebf4` · `frozen-e10eebf4-c47mbil6` | 57 | 涉及附件、识别、退席、逐日重签、改期、改绑、旧入口及测试前置等，另有缺失、跳过及迁移核对未过。按上表修复业务并校正回归前置，保留改绑双场景和原单续填断言。合并版修正路径清单后再全测。 |
| `a2c22c06` · `frozen-a2c22c06-bkjsx7qz` | 3 | `a0f4f35d` 分别验证三次归并读取失败的回滚（TestPER0011WarningError），`bda79b3d` 补接手后离职确认的主号用途及截止核对（TestPER0016P94Confirm），`15ce8348` 按人工依据验证停用识别并拒绝机读（TestPER0022ManualService）。 |
| `15ce8348` · `frozen-15ce8348-0szm8pdj` | 1 | TestPER0037FormalDates 报 driver: bad connection。`fe9655fc` 隔离测试事务取消信号，`fbe36471` 隔离另五处清理事务并检查回滚结果。 |

## 未执行范围和遗留项

按用户 2026-12-27 决定，本轮仅跑 UTC，未做双时区、竞态检测、独立环境复测或新一轮交叉检查。并发、锁、重放与业务地点日期用例仍保留。第 11 批完成后、正式启用前统一跑竞态检测。

1. 真实写入仍关闭。此次只验合成数据与隔离库，未做生产切换。
2. 本地识别响应只验证办理规则。上线前须用获准照片复测真实识别准确度。
3. 真实旧附件和密钥设施迁移尚未执行。
4. 没有短信通知，激活凭据由用户管理人员当面交付。
5. 外部考勤与薪酬投递停在待处理，未取得真实受理或结算回执。
6. 在线 Swagger 未挂载，按同版生成的 OpenAPI 文件核对。
7. 上线时须登记上传清扫作业。
8. 误开账号移交需要两位用户管理人员分别核对与复核，人数不足时保持暂停。
