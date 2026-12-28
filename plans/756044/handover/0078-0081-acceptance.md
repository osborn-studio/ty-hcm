# 756044 第 7～10 批联合验收记录

**2026-12-28 隔离验收通过。** [0078](../tasks/0078-756044-task.md)、[0079](../tasks/0079-756044-task.md)、[0080](../tasks/0080-756044-task.md)、[0081](../tasks/0081-756044-task.md) 共用此记录，覆盖原卡 0044～0066。用户 2026-12-28 同意四批合成一轮验收并减少步骤，按[计划 v1.3](../../756044-20261224-plan.md#revision-v13)执行。真实写入仍关闭。

## 第一步 · 合并版走流程

依据[合并验收走查](0078-0081-walk.md)。本批没有启动独立 admin 进程逐口核对，逐接口核对并入第 11 批的 [0070](../tasks/0070-756044-task.md)。走查用 UTC、`127.0.0.1:55515` 独立 PostgreSQL 17 和合成数据，未跑竞态或全量，结束后服务与隔离库已停并移除。下表省略 TestPER 前缀。

| 版本与证据 | 范围和实际结果 |
| --- | --- |
| `0055e073` 首轮 | 按包串行，196 个顶层用例全过，无跳过。含 0081 末表指定的 13 项：0061 FormalDaily、Search，0062 FormalDetail、ChangedCard，0063 FormalDesk，0064 FormalPhone、FormalDownload，0065 OnboardAxes、FormalLabor、MovePreview，0066 Bindings、Modes、ContractRoutes。另有 0057～0060 全前缀 47、37、32、60 项和 0079 全前缀 7 项。两版均无 0078 前缀，异动按下表实走。 |
| 合入 `49391ec2`（`6e14780d`）后 | 返聘和截止相关 16 项全过，含 0025Works，0030 的 Rehire、NoFile、MergedNumbers、ReturnCompany、ClosedHistory，0048 的 Number、LastNumber、FormalLastNumber、FormalRehire 和 0051FormalRehire。 |

| 流程 | 方式和步骤 | 实际回读 |
| --- | --- | --- |
| 离职与返聘 | 引用现有用例 0079JointCrossCompanyExit、0056FormalExitSettlement、0048FormalRehire、0051FormalRehire，未起服务。发起、审批、确认停权后分两组验证清除和返聘 | 七项仅结六项或未到期不清，七项全结且证据齐全后到期清两份密文，重扫为零。乙公司在用原件、任职和授权保留。甲公司返聘复用原号，另建工作和用途。清除用模拟时钟与日志，未等自然到期 |
| 存量启用 | 引用现有用例 0060FormalGroup、0061FormalDaily、0064FormalDownload、0065OnboardAxes，未起服务。名单预检、经办送核、另一人采用，再查名册、下载及预检 | 核准前无雇佣，重复采用不重建。名册读到原号 0008，核算预检含启用及新入职共两人，无问题，工号、状态、关系和待遇按实际任职核验 |
| 批量入职 | 55516 实起项目服务（NewPersonnelHTTP，Go 测试进程临时适配）。两行 XLSX、导入确认与重放、本人填写、十项核验、审批、报到核实、到岗、在职列表和下载 | 送审预览先遇 409。修正发单主体后同批两人原单办成，名单含上级共 3 人，下载拆包仅工号与姓名两列，原号 0008 和新号 ST00001、ST00002 一一对应。使用唯一建议上级，未走缺上级补选 |
| 在职异动 | 55516 再起项目服务。沿同一工作转正、4001 调至 4002、调薪、派回 4001 支援、提前结束 | 从试用转正式，主岗在 4002，工资组 pay3，待遇依据与实际金额 12947.58 一致。支援末日从入职后第 8 日改为第 6 日，第 7 日起不再支援，二店主岗和原实占保留。两店均核准 pay3，异组支援被拒 |

批量入职的 409 由 `89a8b9b7` 绑定发单主体修复，新增 0059FormalOnboard 先红后绿，关联回归 16 项通过。`e3cd8997` 拆分锁内登记检查后复验 0059FormalOnboard、SameNameReorder 和 0058FormalRetransmit 通过。0064Columns、Mixed、RestrictedFile、AllowedSteward 另验列限制与文件内容通过。走查之后合入的改动如下，用例均按最终全测的 `passed.tsv` 核对，定向结果不计入全测数字。

| 提交 | 变化 | 最终全测通过的用例 |
| --- | --- | --- |
| `8a75e9a1`、`69aae34f`、`0219e8f9` | 用户 2026-12-28 批准“已结束的兼岗补改为不占编制，允许调整编制记录的保护规则”（P113）。凭本单独立批准整段退回已结束兼岗占用，退占后反查原岗和免占凭据并验证锁期回滚。`698f6b31`、`3b201a97` 同步用例，定向 UTC 370 个顶层通过 | `TestPER0071ExemptHistory`、`TestPER0071OneDayReturn`、`TestPER0071ReturnLocked` |
| `a8ac9777` | 核算预检同时核验原兼岗和整段退占批准 | `TestPER0065MovePreview`、`TestPER0065OnboardAxes` |
| `e34c926b` | 复聘按原工作授权和清除期限带入本人资料 | `TestPER0071Rehire`、`TestPER0071RehireWithoutHistory`、`TestPER0071RehirePurged` |
| `702ab1eb` | 恢复后按原受阻依据登记失效终止签署 | `TestPER0071Reapprove` |
| `d24e8e45` | 离职专用确认拒绝已交接的原经办人，见下文此前失败 | `TestPER0016P94Confirm`、`TestPER0016FormerExit` |
| `f064dded`、`3bbd73c6`、`3e66eced` | 只拆分方法：换卡核对阶段判断、退占批量写入与逐日覆盖核对、复聘原工作核权和资料读取。走查记录的 `appendDocket` 21 行已随 `f064dded` 消除 | 相关用例随全测通过 |

## 第二步 · 固定版本与全量

- 冻结提交 `a47ad7b9e40e340d1597b26dc1a4618e35deb687`，后端树 `05ab36d43483f81b431473ef398c56ca143e7a05`，上一验收版 `fbe36471`。
- Mac arm64、UTC，临时 PostgreSQL 17.11 专库，server 四组与其余包分开执行，五路退出码均为 0，专库已停止并移除。2026-12-28 12:46:29 至 14:30:17 UTC，整轮用时 6228.56 秒。
- 发现 174 包，其中 59 个测试包、115 个无测试文件。4542 个顶层、3775 个子项，共 8317 项，失败、跳过、缺失、重复和错误均为 0，100% 通过。新增 445 个顶层、138 个子项。指定 9/9，组合 120/120，路径 59/59，路径差异 0。
- 23 张原卡前缀的顶层用例全部通过：0044 39、0045 42、0046 22、0047 40、0048 53、0049 29、0050 25、0051 35、0052 37、0053 51、0054 53、0055 28、0056 114、0057 47、0058 37、0059 33、0060 60、0061 34、0062 46、0063 32、0064 42、0065 42、0066 5。0066 的装配另由 TestPERContractRoutes、TestPERContractHandoff、TestPERAcceptanceRoutes、TestPERAccessContractRequiresSession、TestPERAcceptanceDenialStaleSession 覆盖。TestPER0079 前缀 7 项通过。
- 本机证据在 `~/lina/.ty-hcm-dev/logs/frozen-a47ad7b9-oaywpby8/`，结论与时间见 `conclusion.txt`、`summary.json`，分组结果与用例见 `group/result.json`、`passed.tsv`。

### 构建与方法

同一冻结提交，Go 1.25.7，UTC，`GOWORK=off`，`GOFLAGS="-p=3 -mod=readonly"`。在 `src/backend` 执行 `go build -mod=readonly ./...` 通过（19 秒）。`make lint` 依次执行 `go vet ./...` 和 `golangci-lint run ./...`，两项均通过（合计 29 秒），lint 0 项。仓库根按 `origin/main`（`e7e4ff4c`）对比 app、pkg 的非生成 Go 文件，运行 `~/lina/.ty-hcm-dev/harness-check/check`，17,086 个方法零违规。四项退出码均为 0。本机日志在 `/tmp/per-756044-a47ad7b9-checks/`。

### 此前失败与处理

以下按 `group/server-0*.log` 和 `group/rest.log` 中顶层失败行计数，子项、包和名单问题不重复计入。走查后先在 `49391ec2` 完整试跑，修复后重新执行整轮，仅冻结版用于签收。

| 未通过版本及日志目录 | 顶层失败 | 原因与处理 |
| --- | ---: | --- |
| `49391ec2` · `frozen-49391ec2-6a5pw2q6` | 10 | TestPER0020Guarded 报“封闭失败 资料清除待处理”，`faf4b23c` 补齐受保护原件清除的独立流水和逐件盘点。TestPER0016FormerExit 在第三人终审返回 409，`635dde3b` 补齐接手重送离职单的人员依据和授权盘点。TestPER0016P94Confirm 是真实业务错误：已交接的原经办人持专项确认权仍能预览，实得 200，应为 403，`d24e8e45` 让离职专用确认拒绝已交接的原经办人，接手人同号重试只执行一次。TestPER0029 的 FormalPurged、FormalNoCard、FormalExpiredCarry、FormalKeeperCard、FormalOnlyCard 五项报“资料清除待处理”，`7f64c59c` 补齐合拆清除夹具的流水和逐件盘点。TestPER0017P22Disabled 预览返回 409，`30c17650` 改按离职专用确认验证停用执行身份。TestPER0015ClosedWindow 预览返回 404，`a47ad7b9` 修正续版窗口用例的正式来源。原断言均保留。该轮另有 2 个子项因父用例失败未执行，冻结版缺失为 0。 |

## 未执行范围和遗留项

按用户 2026-12-28 决定，本轮仅跑 UTC，未做双时区、竞态检测、独立环境复测或新一轮交叉检查。并发、锁、重放与业务地点日期用例仍保留。第 11 批完成后、正式启用前统一跑竞态检测。

1. 真实写入仍关闭。此次只验合成数据与隔离库，未做生产切换。
2. 外部考勤、薪酬和停权回执未对接，未取得真实受理、结算或停权回执。
3. 资料清除只验合成数据。生产库外副本、对象锁、独立删除器及隔离恢复持续停写仍需部署验证。
4. 55 张线稿和页面动作属前端，本轮只验后端接口和用例。
5. 暂存文件清扫作业上线时须登记。
6. 跨主账调动仍拒绝。招聘转入留给招聘模块。
7. 逐接口核对并入第 11 批 0070，本批未单独做。
8. 0050 待接清单的“实库并发核准两份不同申请仅一次成功”未单独验证，`TestPER0050IssueRace` 只验并发发起，留第 11 批 0071。
9. 返聘侧多段工作主号仍按单段假设，需另核。
