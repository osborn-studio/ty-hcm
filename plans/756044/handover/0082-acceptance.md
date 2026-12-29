# 756044 第 11 批验收记录

**2026-12-28 隔离验收通过。** [0082](../tasks/0082-756044-task.md) 用此记录，覆盖原卡 0067～0072。只跑 UTC，只验合成数据与隔离库。真实写入仍关闭。

## 第一步 · 分项核对

各卡的过程记录见 [0067](../tasks/0067-756044-task.md)、[0068](../tasks/0068-756044-task.md)、[0069](../tasks/0069-756044-task.md)、[0070](../tasks/0070-756044-task.md)、[0071](../tasks/0071-756044-task.md)、[0072](../tasks/0072-756044-task.md)。下列用例均按冻结版全测的 `passed.tsv` 核对，带构建标签的实服和测量用例按卡内记录。

| 原卡 | 收口结论 |
| --- | --- |
| 0067 | TestPER0067 前缀 19 个顶层用例通过。扫描响应、追踪、错误表、临时文件及每例 99 张表，未检出测试敏感标记。 |
| 0068 | TestPER0068 的 Upgrade、Daily、FormalBalance、Cutover、Legacy、Retired、Gate、Forward、Restore 共 9 项通过。 |
| 0069 | TestPER0069 的 Race、Interrupt、Reserve、Date、Move、Card、Disable、Pool 共 8 项通过。容量见下节。 |
| 0070 | 逐接口核对 134 个接口，见卡内记录和[接口说明](../../../docs/endpoints/modules/PER-api-and-sequence.md)。 |
| 0071 | 场景核对见下节。 |
| 0072 | 134 个操作、230 个消息锚点交接。TestPER0072Contract、TestPERContractRoutes、TestPERContractHandoff、TestPERContractExample 通过。 |

### 0069 容量

`da3ad6ed` 实测，1 万人样本、50 并发连续 5 分钟。列表 10941 次，P95 1.450 秒；详情 10915 次，P95 1.418 秒。错误、超时、429 均为 0，达到 2 秒指标。万行预检 0.68 秒，达到 60 秒指标。

`5b89a820` 只改了同名旧档的日期判断和测试，没有重测容量。本项按 `da3ad6ed` 的实测结果签收。

### 0071 场景核对

把第二步完整测试的日志转成逐项记录，加上 P19 测量记录，`TestPER0071Checklist` 和 `TestPER0071Scenarios` 通过。123 条中 P09 按 PRD 6.15 归薪酬模块，其余 122 条的后端部分都有本轮通过记录。P49、P50、P53、P63、P69、P79 等的页面部分归前端计划 747285，该计划另行送审。

## 第二步 · 固定版本与全量

- 冻结提交 `5b89a8200dd4fdebeae6537fe5810fad056c70c3`，后端树 `daeefb3a662be329ee6064b6cf4a6d7a6f41d346`，上一验收版 `a47ad7b9`。
- Mac arm64、只跑 UTC，server 四组与其余包分开执行，五路退出码均为 0。2026-12-28 20:12:52 至 22:01:40 UTC，整轮用时 6528.27 秒。
- 发现 174 包，其中 59 个测试包、115 个无测试文件。4624 个顶层、3996 个子项，失败、跳过、缺失、重复均为 0。新增 82 个顶层、221 个子项。指定 9/9，组合 120/120，路径 59/59，路径差异 0。
- 同版 `go build`、`go vet`、`make lint`（0 issues）通过。
- 冻结后的 `da1f9ec8` 只改四个测试文件的注释和拆分，断言、测试名和业务代码不变。方法检查 17,544 个，零违规。四个文件的 6 个顶层、10 个子项重跑通过，没有再跑全量。
- 本机证据在 `~/lina/.ty-hcm-dev/logs/frozen-5b89a820-5lpvpkgy/`，结论与时间见 `conclusion.txt`、`summary.json`，分组结果与用例见 `group/result.json`、`passed.tsv`。

### 此前失败与处理

按 `group/server-0*.log` 中顶层失败行计数，子项不重复计入。修复后重新执行整轮，仅冻结版用于签收。

| 未通过版本及日志目录 | 顶层失败 | 原因与处理 |
| --- | ---: | --- |
| `da3ad6ed` · `frozen-da3ad6ed-mdonghda` | 27 | 7 项是业务问题：上海 0～8 点按 UTC 时刻筛同名旧档，漏掉标记或工号经历。`5b89a820` 改按原账套业务日筛选，先留失败用例 `TestPER0028ArchiveLocalDay`。其余 20 项是测试的日期写法，随 `5b89a820` 修正。27 项在冻结版全部通过。 |

### 本批修好的业务问题

| 问题 | 修复提交 | 冻结版通过的用例 |
| --- | --- | --- |
| 审批前不能取消办理，删除未发草稿不清个人资料和独占原件 | `24d6b764`、`87f343b5` | `TestPER0043CancelHTTP`、`CancelRaceHTTP`、`CancelTakeoverHTTP`、`CancelArrivalHTTP`，`TestPER0035DeleteDraftHTTP` |
| 到岗后旧照片链接没有失效 | `8d51c369` | `TestPER0071ArrivalPhotoLifecycle` |
| 按原内容重新填写的入职单不能提交 | `4957ede6` | `TestPER0071ReopenedHire`、`ReopenedWitness`、`OrdinaryTruth` |
| 到岗当面核对和改期重核被误拒 | `1b9ca611` | `TestPER0041ExpiryRecheckHTTP`、`TestPER0071ProxyWitnessHire`、`ReopenedWitness` |
| 跨账套冲突提示不写明单号、日期和下一步 | `da3ad6ed` | `TestPER0071CrossBookConflict`。有权时提示单号、日期和下一步，无权时只提示联系有权限的 HR |
| 上海 0～8 点筛不到当天的同名旧档标记和工号经历 | `5b89a820` | `TestPER0028ArchiveLocalDay`，以及 `da3ad6ed` 失败的 0028 五项、0060 两项 |

## 未执行范围和遗留项

本轮只跑 UTC。正式启用前的检查另做。

1. 真实写入仍关闭，没有做生产切换。
2. 竞态测试留到正式启用前。
3. 真实证件照片识别准确率、旧附件和密钥迁移、库外副本清除、外部考勤薪酬停权回执、上线定时作业登记、在线接口页面都没有做。
4. 55 张线稿的页面未开发。页面还缺 10 处内容，涉及原卡 0034、0044、0061～0064，这 6 张改回“进行中”，由[后端补齐计划 227752](../../227752-20261228-plan.md) 补。本批只验了接口和业务规则，没有按页面逐列核对。
