# 停用，当前对照未通过

本次 v8 为 NO_RELEASE。全量启动器、后续卡入口与原计划指引均未获放行，不能用于任何正式门禁，不得重复开跑。全量仍沿用原批准流程。下方仅保留原始设计说明。

只读复核请在本目录执行 python3 -IB diagnose.py。查看 v8/NO_RELEASE.json、v8/expected.tsv、v8/observed-failed.tsv、v8/diff.tsv 和各路 full.log 及其退出码。全量 verify.py 按设计拒收，不生成 report.json。发现和原始日志分别保留在 v8/discover 和 v8/{rest,s1,s2,s3,s4}。

第 8 卡同版全量 1,724 个顶层均启动，1,714 通过。余包路在独立回环上使用 55761，迁移 9 项与 localdb 的 TestOrgUXIsolationSample 被原目标校验拒绝，TestPER0003FenceQualifiedInstaller 的 11 个子项未启动。指定项通过 8/9，组合 120/120，路径 40/40。四组 server 的 487 顶层和 318 子项逐名一致，最慢包内 496.717 秒。全测尝试 587.711 秒，含分发和清理 599.032 秒，发现另用 164.644 秒。不得据此宣称全量加速通过。

若另获授权，应在新的独立网络命名空间内沿用 127.0.0.1 的 55488 端口，并复核每路真实端口与隔离身份。源码依据为 internal/data/migrations/per_fence_test.go 的 fenceTarget、per_connection_0003_test.go 的 perOldWriter，以及 internal/uxisolation/target.go 的 automation。不得改动这些校验或复用宿主机的库。重新对照前需重新确认锁、CPU 和容量，保留本次失败。

---

# 原设计草稿，禁止照此运行

目录只供 TEST_HOST 的主负责人在批准范围内使用。这里仅处理全量测试。逐卡前置验收、独立复核、目标测试、迁移、构建、vet、lint、性能判定和正式签收仍由主工程逐条执行。本目录不写正式状态，不改原工具、仓库或服务。

## 只读复核本次对照

进入 ~/PROJECT_ROOT/split8。以下命令读取已完成的 v8 原始证据，不启动 Go 或数据库。首次生成报告由对照负责人执行，已有报告会逐项重算核验。

```sh
umask 077
sha256sum -c --quiet scripts.sha256
python3 -IB verify.py v8
python3 -IB audit.py v8
```

- v8/manifest、original.start、original.end 和各路 first、last 是逐文件 SHA-256 清单。v8/discover/package-list 与 discovered.log 分别记录同版实际编译包、文件与 Go 测试发现。c8 是最初摘要校验中止的准备目录，未执行用例。
- v8/plan.json 保存完整包路径、顶层、来源文件、分组、CPU 与旧时长估计。旧清单供核验和估算。当版所有包与可执行顶层由 go list 和 go test -list=. 重新产生。server 按整个测试文件分给四组，完整父项名精确锚定，子项不拆。rest 显式列出其余所有包，不用 -run。每路保留 go test -mod=readonly -count=1 -v -timeout=150m，GOFLAGS=-p=4。五路合计另受同一 150 分钟截止时间限制。
- v8/rest、s1、s2、s3、s4 各自的 command、args、full.log、full.log.exit、wrapper.exit、sums、network、identity、system、schemas、others、sessions 和 stop 可查原始执行及清理。私有合成库数据和原始应用日志只在授权范围留存，不转发内容。v8/process.json 记录控制器收到的五个进程退出码。各路只共享同一份私有模块依赖副本与只读工具，使用独立源码副本、构建缓存、临时目录、HOME、PG 17.11 新集簇、测试库和仅含回环的网络命名空间。fsync、full_page_writes、synchronous_commit 均开，保留逐例迁移。原工程锁 run/exclusive 仅读打开后由控制器独占。
- v8/expected.tsv、actual.tsv 可按包路径和完整测试名字比对层级、RUN、PASS、秒数与路号。无测试文件的包用空名标识。v8/report.json 给出各路与总时长、清单摘要和原始日志指纹。日志结构按完整包路径、全名、父子层级、唯一运行与通过、包尾和退出码核验。audit.py 对第 8 卡另用独立计数器重读原文，再以内存反例检查漏项、重复、错组、伪成功等拒绝路径。不会拼接伪造单包 ok 或全量日志。
- times.execute 取最早启动到最晚结束，含 Go 编译。launchThroughCleanup 还含分发、建库和停库。prepPlusLaunch 加上当版发现与准备，未计首次搭建、人工停顿及外部其他门禁。elapsedFromPrepInclManualWait 保留人工间隔。原全量耗时按原日志创建至原退出码写入计算，和原单包计时分列。CPU、计划和缓存目录不同，实测值只描述这次对照。

## 后续卡仅由主负责人执行

仅在本次 EXACT、audit.py 成功且主负责人确认后采用。先核当前资源及分配，预留逻辑 CPU 0 至 23 和仅回环端口 55761 至 55765。四路分别用 0,2,4,6 和 1,3,5,7 及 8,10,12,14 和 9,11,13,15。余包用 16 至 23。启动前要求可用内存超 48 GiB、磁盘超 65 GiB。每卡新增独立目录需做容量管理，工具不会自动删除旧证据。主流程不能同时再开原全量或持有同一把锁。若锁忙，启动器拒绝开库。

主负责人在前置门禁完成并核准快照与定向日志后，用绝对路径和独立核验过的摘要传参。LABEL 为新标签，限小写字母、数字、连字符，最长 12 位。SNAP 为 run 下只读冻结快照目录名，MANIFEST_SHA 为 logs 下同名清单摘要。PREV 为上张已核准目录标签，首张取 v8。PREV_SHA 为上张 report.json 的已核准摘要。TARGET 为当版 logs 下原生 .target.log 的绝对路径，须有同名前缀 .start 及 .target.log.exit。TARGET_SHA 取独立定向原始日志的已核准指纹。next.py 只接受第 9 卡起相邻版本，不会重开第 8 卡。

```sh
cd ~/PROJECT_ROOT/split8
umask 077
sha256sum -c --quiet scripts.sha256 &&
python3 -IB next.py "$LABEL" "$SNAP" "$MANIFEST_SHA" "$PREV" "$PREV_SHA" "$TARGET" "$TARGET_SHA"
```

只认可进程零退出、FULL_ONLY 和本次唯一目录下完整 report.json 同时成立。对照时以同快照原始全量日志为准。后续卡使用上卡已核准完整事件和当卡新增 TestPERNNNN 顶层及其同版独立定向子项的并集，另与当版全包发现逐项核对。对新包、旧用例移除、旧父项增删子项、额外命名、基准变更或新依赖导致的不匹配，一律先停查，不能凭本次待核结果修改期望值。定向运行原生无匹配包标记只在读取定向佐证时识别，全量一律拒收。后续编排入口未实跑其他卡。

## 失败与回退

任一差异、非零退出、超时、缺日志、残余、非正常停库或缺少核准证据均不得放行。保留全部失败材料，先让本次私有进程正常收尾，核对五路 stop 和无 postmaster.pid。清理异常交主负责人，仅操作确认属于该路的私有实例。不要强删目录、改退出码或改写旧日志。主负责人按原流程恢复整包单路 go test -mod=readonly -count=1 -v -timeout=150m ./...，照旧使用同版本新专库、原全量互斥、原验收及业务性能门禁。工具不会自动回退重跑。
