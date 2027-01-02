# 部署依赖清单

[部署手册](runbook.md) · [总方案](../../203216-20270101-plan.md)

2027-01-01 按提交 `49e6711` 逐个读代码整理，2027-01-02 在 GitHub 的临时机器上按手册走通一遍后改正。没有在真正的服务器上部署过。下文的 `S` 指 `src/backend/app/admin/service`。

## 1. 要运行哪些东西

| 名称 | 来源 | 作用 | 常驻 |
| --- | --- | --- | --- |
| `server` | `S/cmd/server` | 后端。不带参数就是启动服务 | 是，只能一个 |
| `provision` | `S/cmd/provision` | 装数据库结构，开通企业和第一位管理员 | 否 |
| `permit` | `S/cmd/permit` | 清点目标库、演练、签发安装许可。服务器上只用来清点 | 否 |
| 网页文件 | `src/frontend/admin/vue-vben/apps/admin/dist` | 浏览器打开的页面，由构建产生 | 由小容器提供 |
| PostgreSQL 17 | 官方镜像 | 数据库，需要 `btree_gist` 扩展（官方镜像自带） | 是 |

- 后端启动时不会自动装结构，也不检查结构版本。
- 后台每分钟做一次到期清除、导出清理和离职截止，由同一个后端进程执行。开两个实例会重复做，所以只能一个。
- 登录状态存在内存里，重启后所有人要重新登录。
- 编译必须带 `GOEXPERIMENT=jsonv2`，否则失败。镜像里用 Go 1.26.12、Node 22.24.0、pnpm 10.19.0。`go.mod` 写的最低版本是 1.25.7，但 1.25 已不再更新。

## 2. 环境变量

「机密」为「是」的，只能由用户本人在服务器上录入，不能发到聊天、仓库或命令行参数里。

### 2.1 常驻服务

| 名称 | 用途 | 必填 | 机密 | 格式 | 谁提供 | 读取位置 |
| --- | --- | --- | --- | --- | --- | --- |
| `PLAT_DSN` | 数据库连接 | 是 | **是** | `postgres://` 连接串，端口不能省。必须和 `PLAT_DB_TARGET` 登记的库相同 | 用户 | `S/cmd/server/main.go:42`，限制在 `S/internal/localdb/local.go:35-56` |
| `VITE_AES_KEY` | 登录口令传输加密，前后端要相同 | 是，长度不对不启动 | 否，会写进公开页面 | 16、24 或 32 字节 | 每次构建随机生成，记在网页镜像的标签里。部署脚本自动取来给后端，不用人填 | `S/cmd/server/main.go:92` |
| `VITE_FEISHU_SDK_URL` | 飞书客户端脚本的地址 | 是，缺了在飞书里不能免登，只能用口令 | 否 | https，写明固定版本，例如以 `-1.2.3.js` 结尾。构建网页时定，改了要重新构建 | 固定写在工作流里，旁边注明飞书文档的出处和核实日期 | `apps/admin/src/stores/feishu/client-code.ts` |
| `PLAT_LISTEN_ADDR` | 监听地址 | 是，填 `0.0.0.0:7788` | 否 | 完整的 IP 和端口 | 编排写死 | 已写好，C1 |
| `PLAT_TRUSTED_PROXY` | 可信代理，用来认出来访者地址 | 是 | 否，但不写进仓库 | 两个单独地址：网页容器和网关 | 编排按配置拼出 | 已写好，C4 |
| `PLAT_DB_TARGET` | 登记允许连接的库 | 是 | 否 | `db:5432/<库名>`，与连接串逐字相同 | 编排按配置拼出 | 已写好，C2 |
| `PLAT_DB_MARK` | 库标记，防止连错库 | 是 | 否 | `trial` 或 `production`，与库里的 `plat.mark` 相同 | 编排按环境类别给 | 已写好，C2 |
| `PLAT_WORKSPACE` | 开启工作区 | 是，填 `1` | 否 | `1` | 编排写死 | `S/cmd/server/main.go:119` |
| `PLAT_BOOKS` | 开启账套和人事 | 是，填 `1` | 否 | `1`，依赖上一项 | 编排写死 | `S/cmd/server/main.go:126` |
| `PLAT_DIRECTORY_ONLY` | 只开目录的旧模式 | 填 `0` | 否 | `0` | 编排写死 | `S/cmd/server/main.go:115` |
| `PLAT_DIRECTORY_PORT` | 改端口 | 否 | 否 | 1 到 65535，地址仍是 `127.0.0.1` | 不用 | `S/internal/server/http.go:57` |
| `PLAT_READ_HEADER_TIMEOUT` | 收完请求头的时限 | 否 | 否 | `1s` 到 `1m`，默认 `10s` | 不用 | `S/internal/server/read_limit.go` |
| `PLAT_READ_BODY_TIMEOUT` | 收完带照片的请求的时限 | 否 | 否 | `30s` 到 `30m`，默认 `5m`。员工网络很慢时调大 | 不用 | `S/internal/server/read_limit.go` |
| `PLAT_DB_MAX_OPEN_CONNS` | 数据库连接上限 | 否 | 否 | 正整数，不超过数据库总连接数的三分之一 | 编排写 `15` | `S/internal/localdb/local.go:82` |
| `PLAT_PER_LEGACY_DISABLED` | 关掉旧人事入口 | 建议填 `1` | 否 | `1` | 编排写死 | `S/internal/service/per_legacy_gate.go:18` |
| `PLAT_PER_MATERIAL_DIR` | 附件目录 | 是，缺了不能上传和查看附件 | 否 | 绝对路径，可写 | 编排写死 | `S/internal/perstore/material.go:27` |
| `PLAT_PER_KEYS_FILE` | 人员资料加密密钥文件 | 是，缺了服务能启动，但证件等加密业务停用 | 路径不是，**文件内容是** | 绝对路径，文件权限 600 | 密钥保管人 | `S/internal/data/per_personnel_keys.go:27` |
| `PLAT_PER_SOURCE_DIR` | 已核准的原始证据 | 用到时填 | 内容敏感 | 目录，每份 `<摘要>.json`，不超过 16 KB | 用户 | `S/internal/perstore/evidence.go:66`、`old_staff.go:23` |
| `PLAT_SCOPE_CATALOG_FILE` | 权限目录 | 是，缺了没有可分配的业务权限 | 内容敏感 | JSON 数组，不超过 1 MB | 用户核准 | `S/internal/scopecatalog/read.go:19` |
| `PLAT_GRANT_BASIS_FILE` | 授权依据 | 分配权限时要 | 内容敏感 | JSON，不超过 1 MB | 用户核准 | `S/internal/grantbasis/catalog.go:65` |
| `PLAT_VERIFIED_PEOPLE_FILE` | 已核实的人员名单，建账号和增设系统管理员用 | 是，缺了增设不了第二位管理员，新授权会一直待核 | 内容敏感 | JSON 数组，不超过 1 MB | 用户核准 | `S/internal/accounts/people.go:27` |
| `PLAT_ROLE_TEMPLATE_FILE` | 角色模板核准 | 用到时填 | 否 | JSON，不超过 1 MB | 用户核准 | `S/internal/roletemplate/approval.go:32` |
| `PLAT_BOOK_APPROVAL_FILE` | 增开账套的核准 | 用到时填 | 内容敏感 | JSON 数组，不超过 1 MB | 用户核准 | `S/internal/bookopening/catalog.go:51` |
| `PLAT_ORG_APPROVAL_FILE` | 组织资料核准 | 用到时填 | 内容敏感 | JSON 数组，不超过 8 MB | 用户核准 | `S/internal/directory/org_source.go:57` |
| `PLAT_FLOW_SOURCE_FILE` | 审批附带材料 | 用到时填 | 内容敏感 | JSON，不超过 8 MB | 用户核准 | `S/internal/directory/workflow_source.go:27` |
| `PLAT_ACCESS_CASE_FILE` | 权限案例材料 | 用到时填 | 内容敏感 | JSON，不超过 1 MB | 用户核准 | `S/internal/accesscase/load.go:24` |
| `PLAT_PER_OCR_DIR`、`PLAT_PER_OCR_SLOTS` | 证件识别 | 否，首批不填 | 否 | 目录，数量 1 到 8 | 不用 | `S/internal/service/per_recognition_config.go:24,51` |

业务资料文件的共同规则：不填变量，按没有资料处理。填了但文件缺失或损坏，对应业务会拒绝办理。只有权限目录例外，文件不存在按空目录处理。所以没有的文件要整行删掉，不要留着路径。

飞书登录的变量由飞书那一路定，见 [设计](../feishu/design.md) 第 535 行起。其中 `PLAT_FEISHU_APP_SECRET` 是机密。

### 2.2 装结构和开通企业

只在执行那一条命令时给，用完不留在配置里。

| 名称 | 用途 | 机密 | 读取位置 |
| --- | --- | --- | --- |
| `PLAT_PER_PERMIT` | 装结构的签名许可。至少两份，每份只用一次，会过期 | 否，但要控制传播 | `S/internal/localdb/local.go:152` |
| `PLAT_PER_VERIFY_KEY` | 核对许可的公钥 | 否 | 同上 |
| `PLAT_PER_RECEIPT` | 安装回执，每份许可配一个新文件，必须是还不存在的绝对路径 | 否 | `S/internal/localdb/per_receipt.go:24` |
| `PLAT_PROVISION_APPROVED_DIGEST` | 另一人核准后的申请摘要 | 否 | `S/cmd/provision/main.go:60` |
| `PLAT_PASSWORD` | 第一位管理员的口令，12 到 72 字节 | **是** | `S/cmd/provision/main.go:89` |

`server init-local` 不用于试用站和正式站，部署一律用 `provision`。它把企业名写死成本地验收用的名字（`S/internal/localdb/account.go:67`）。相关变量 `PLAT_BOOK_CODE`、`PLAT_BOOK_NAME`、`PLAT_BOOK_ZONE`、`PLAT_APPROVAL`、`PLAT_ADMIN_UNTIL`、`PLAT_ADMIN`（`S/cmd/server/bootstrap.go:22-65`）因此都不用填。

### 2.3 平时不用的维护命令

| 名称 | 什么时候用 | 机密 | 读取位置 |
| --- | --- | --- | --- |
| `PLAT_PER_CONFIG_FILE` | 录入人事规则，口令从标准输入给 | 文件内容敏感 | `S/internal/perconfig/run.go:67` |
| `PLAT_RECOVERY_TENANT_ID`、`_BOOK_ID`、`_USER_ID`、`_PERSON_KEY`、`_APPROVAL`、`_REQUEST_ID`、`_UNTIL`、`_APPROVAL_FILE` | 找回管理员 | 内容敏感 | `S/cmd/server/recover.go:32-46`、`S/internal/adminrecovery/registration.go:39` |
| `PLAT_PER_PURGE_JOURNAL_DIR` | 到期清除记录的目录。空着就不清除。由 `purge.sh` 改写 | 否 | `S/cmd/server/personnel_purge_ledger.go` |
| `PLAT_PER_PURGE_JOURNAL_FIRST` | 只在首次启用那一次命令里设为 1，由 `purge.sh init` 带上 | 否 | 同上 |
| `PLAT_PER_RECOVERY_DRAFT`、`PLAT_PER_SIGN_PRIVATE_FILE` | 待签清单、签名私钥。**私钥只在离线机器上用** | **是**（私钥） | `S/cmd/server/personnel_purge_recover.go` |
| `PLAT_PER_SIGN_KEY` | 核对维护清单签名的公钥 | 否 | `S/cmd/server/personnel_maint_secret.go:20` |
| `PLAT_PER_RECOVERY_FILE`、`PLAT_PER_RECOVERY_ISOLATED` | 恢复旧备份后重新清除资料。命令在任务 0010 的分支上接好，合并后才能用 | 内容敏感 | `S/cmd/server/personnel_recover_command.go:70,127` |
| `PLAT_PER_MAINT_EXECUTE`、`PLAT_PER_TRIAL_FILE`、`PLAT_PER_TRANSFER_FILE`、`PLAT_PER_RESEAL_FILE`、`PLAT_PER_RETIRE_FILE` | 旧数据转换和换密钥 | 内容敏感 | `S/cmd/server/personnel_maint_io.go:38` 和同目录的 `per_*_command.go` |

## 3. 目录和数据卷

| 内容 | 服务器位置 | 容器内位置 | 谁可写 | 进备份 |
| --- | --- | --- | --- | --- |
| 数据库 | 卷 `HRM_DB_VOLUME` | `/var/lib/postgresql/data` | 数据库容器 | 是 |
| 附件 | 卷 `HRM_MATERIAL_VOLUME` | `/data/material` | 后端 | 是 |
| 到期清除记录 | 卷 `HRM_PURGE_VOLUME` | `/data/purge` | 后端和维护命令 | **否，另存一份单独保管** |
| 业务资料 | 部署目录 `config/` | `/etc/hrm` | 人工，容器只读 | 是 |
| 加密密钥 | 部署目录 `keys/` | `/run/hrm-keys` | 只有维护命令 | **否，单独保管** |
| 安装回执 | 部署目录 `receipts/` | `/receipts` | 只有维护命令 | 人工留存 |
| 备份 | 部署目录 `backups/` | 不挂载 | 备份脚本 | 另拷一份到别处 |

- 附件是平铺的随机文件名，写入后不改。证件照片等原件在目录里是原样保存，不是加密后的，所以卷和备份都要当敏感资料管。
- 数据库里的 `files` 表登记了文件名、内容摘要和大小，备份脚本据此核对。分批上传的临时块也会备份，但没有逐块核对。
- 密钥目录必须整个挂载。登记密钥时程序会在同目录建锁文件并改名替换，只挂单个文件会失败。
- 后端和维护命令以编号 10001 的用户运行，`config/`、`keys/`、`receipts/` 要归它所有。

## 4. 启动前的资料和先后顺序

1. 空数据库，由 `db-init.sh` 用超级用户做这几件事：
   - 建后端登录名和业务库。
   - 建一个不能登录的停用角色，许可校验要求必须有。
   - 把 `btree_gist` 装进 `public`，另建模式 `hrm` 放业务表，并设好 `search_path`。表不能放进 `public`：程序会统计当前模式里的全部函数（`S/internal/data/migrations/per_catalog.go:166`），扩展的函数混进去，结构指纹就对不上。已在临时机器上用这种做法从空库装到 0011。
   - 写库标记 `plat.mark`。
2. 第一份签名许可和一份新回执，执行 `provision prepare`，空库装到 0010。
3. 第二份签名许可和另一份新回执，再执行一次，0010 装到 0011。少了这步，保护规则没有装上。
4. 开通申请。一人填写，`provision review` 算出摘要，另一人核对后把摘要交回。
5. `provision apply`，开通企业、账套和第一位管理员。记下企业编号和账套编号。
6. 有了编号，才能做权限目录和密钥文件，因为两者里都要写企业编号。
7. 启动后端，或重启让它读到密钥。密钥只在启动时读一次。
8. 准备人和核对人两个账号，必须是不同的人。
9. `personnel-config` 的 `init-key`，补密钥校验值。
10. 按顺序录规则：内部人员编号、各公司工号、查重、导入模板、启用日期、锁定期、算薪资料、审批规则。每条由准备人提交、核对人确认。详见 [操作说明](../../../docs/endpoints/modules/PER-config-operations.md) 第二节。
11. `catalog-check` 和 `check` 没有缺项，才能启用人事。

**签发工具已写好。** 见[任务 0017](../tasks/0017-203216-task.md)。许可最长有效 1 小时，要分两轮签，签发人和执行人要约好时间。签发人的电脑要有 OpenSSL 3 以上，Mac 自带的那个不行。

## 5. 必须由用户本人准备

**在服务器上录入的机密**

- 数据库超级用户口令、后端数据库口令，写入 `db.env` 和 `app.env`
- 飞书应用密钥，写入 `app.env`
- 第一位管理员的口令，执行开通时输入
- 人员资料加密密钥文件，由保管人放入 `keys/`

**不能放在这台服务器上**

- 签许可的私钥
- 备份解密的私钥

**不是机密、但要用户定的资料**

- 对外域名和解析
- 网关网络里分给 HRM 的空闲地址，由网关负责人给
- 谁签许可、谁保管密钥、谁填规则、谁核对
- 核准过的权限目录、人员名单、授权依据、角色和门店名单

## 6. 不部署证件识别会怎样

- 后端照常启动，不报错。识别功能显示为停用，版本记为 `MANUAL`（`S/internal/service/per_recognition_config.go:22-46`）。
- 照片照常上传和保存。身份证、银行卡内容由人事对着照片手工填写和核对。
- 不会有后台识别任务占用 CPU。
- 首批建议不部署。识别要另占约 2 核和 2 GB 内存。现有记录也只在 arm64 上试过，没有在 amd64 上验证。

## 7. 对代码改动的依赖

编号和变量名以 [code-changes.md](../architecture/code-changes.md) 为准，部署文件已经对齐。

2027-01-02：C1 到 C10 都已写好并合到 `codex/hrm-launch`，在临时机器的容器里走通。表里「原来」一列说的是改动前的代码。

登记部署库以后，`PGHOSTADDR`、`PGSERVICE`、`PGOPTIONS` 有任何一项不为空，程序都拒绝连接。编排和配置文件里不要设这三项。

| 编号 | 部署需要什么 | 原来 | 没有会怎样 |
| --- | --- | --- | --- |
| C1 | 可设置的监听地址 `PLAT_LISTEN_ADDR` | 写死 `127.0.0.1:7788`（`S/internal/server/http.go:54`） | 网页容器连不到后端，无法部署 |
| C2 | 登记部署库 `PLAT_DB_TARGET` 和库标记 `PLAT_DB_MARK` | 只认 `127.0.0.1` 和 `plat_dev` | 后端连不上数据库容器 |
| C4 | 认出来访者地址 `PLAT_TRUSTED_PROXY` | 不读任何来源地址 | C1 会拒绝对外监听，登录限制也没有依据 |
| C5 | `/readyz` 健康检查 | 没有 | 脚本不能判断新版是否正常 |
| C6 | 登录次数限制 | 没有 | 不能对外开放 |
| C9 | 演练和签发许可的工具 | 没有 | 空库装不起来 |
| C7、C8 | 停机收尾、启动失败说明原因 | 没有 | 能部署，但出错时较难查。已写好，见[任务 0020](../tasks/0020-203216-task.md) |
| C10 | 菜单图标打进页面包 | 运行时去外部取图 | 能部署，但浏览器会访问第三方 |

另外两项不在上面的清单里：

- **恢复旧备份后重新清除资料。** 合并前的正式入口固定拒绝。任务 0010 已接好并通过测试，部署脚本也改好了，试用站的做法已在临时机器上走通。正式站仍不能启用旧备份，要由人审查后再放开，见 [手册](runbook.md) 第 8 节。
- **10 秒处理时限。** 后端先收完正文再开始计时，照片传得慢不会占用办理时间，见[任务 0030](../tasks/0030-203216-task.md)。网页容器仍先收完照片再转给后端，两处不冲突。
