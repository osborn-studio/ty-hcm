# 01 组织与权限、02 员工与任职：逐模块盘点

2027-01-01，提交 `49e6711`。**全部是读代码得出的结论，没有启动过软件，没有点过页面。** 文中「代码齐全」只表示页面、接口和后端处理都找到了，不表示已经试过能用。

缺口清单在 [gaps.csv](gaps.csv)，下文用 G01 这样的编号引用。[总方案](../../203216-20270101-plan.md)里和本文不一致的地方列在[第 7 节](#s7)。

[1 总表](#s1) · [2 先看这四件事](#s2) · [3 页面对照](#s3) · [4 员工与任职](#s4) · [5 组织与权限](#s5) · [6 文字问题](#s6) · [7 要更正总方案的地方](#s7) · [8 没核实的](#s8)

<a id="s1"></a>

## 1. 总表

| 模块 | 能不能用 | 主要缺口 | 严重程度 |
| --- | --- | --- | --- |
| 我的待办、我发起的、我已办理、卡住的单据 | 代码齐全 | 事项筛选里有两个「改入职日期」，其中一个查不到东西（G09） | 低 |
| 花名册 | 代码齐全 | 没发现缺口 | 无 |
| 员工详情、修改资料 | 代码齐全，缺一处 | 岗位变动记录不写「转正、晋升、调店」这类类型（G08） | 中 |
| 员工入职 | 代码齐全 | 证件自动识别要另装，上线前还要测准确率（G07） | 高 |
| 我的入职 | 代码齐全 | 只做了电脑版（归手机子任务） | 见手机子任务 |
| 员工异动 | 代码齐全 | 没发现新缺口，已知异常归缺陷子任务 | 见缺陷子任务 |
| 员工离职 | 代码齐全，有前提 | 要先完成「授权来源清点」，完成后又影响页面授权（G02） | 高 |
| 录入在职员工、批量导入、重新入职 | 代码齐全 | 没发现缺口 | 无 |
| 导出 | 代码齐全 | 没发现缺口，不能导出证件、银行卡和工资 | 无 |
| 合并重复档案、撤销误合并 | 代码齐全 | 提示文字难懂 | 低 |
| 资料权限 | 代码齐全 | 指定 HR 负责人的页面没有线稿 | 低 |
| 组织 | **能看，改不成** | 没放组织核准文件时，新增、改名、停用最多存成草稿（G04） | 高 |
| 岗位 | 代码齐全 | 没发现挡路的缺口 | 无 |
| 用户 | 代码齐全，有前提 | 关联真人要先放人员核准名单（G05）。少了按岗位、角色、状态筛选（G11） | 高 |
| 角色、业务授权 | **正式启用后可能存不上** | 完成清点后，页面上新给的业务授权会被拒绝（G02） | **高** |
| 组织变更的待办和审批规则 | **有人事权限的人找不到** | 首页被人事待办顶替（G03） | 高 |
| 账套 | 能切换，不能新开 | 开新账套要核准文件（G13） | 低 |
| 登录和首次激活 | 能登录，缺一块 | 没有改密码，也没有忘记密码和重置（G01） | **高** |
| 操作审计 | **没有页面** | 需求里有，没做（G06） | 中 |

02 的页面和按钮基本齐全。**真正的问题在 01：授权、组织变更和密码。**

<a id="s2"></a>

## 2. 先看这四件事

### 2.1「真实写入仍关闭」是什么意思

**没有一个单独的业务开关。** 这句话的意思是：还没有在正式环境里对真实资料启用。

| 设置 | 默认 | 管什么 | 预览里 |
| --- | --- | --- | --- |
| `PLAT_WORKSPACE=1`、`PLAT_BOOKS=1`，且 `PLAT_DIRECTORY_ONLY` 不是 1 | 关 | 三项同时满足，才有人事页面和接口，后台才会自动停权、清理导出文件 | **开** |
| `PLAT_PER_LEGACY_DISABLED=1` | 关 | 停掉旧版的发起接口。新页面都不用这些接口 | 开 |
| `PLAT_PER_MAINT_EXECUTE=1` | 关 | 只管技术人员用的维护命令 | 没设 |

- 关着的时候，人事接口整组不存在，不是按钮变灰。页面上没有「写入已关闭」的提示，也没有代码按这个开关隐藏按钮。
- **预览里写入是开的。** 点「提交」「同意」「确认到岗」会真的存下来，只是存进虚构资料库。

| 内容 | 位置 |
| --- | --- |
| 开关判断 | `src/backend/app/admin/service/cmd/server/personnel_export_cleanup.go:41` |
| 启动时选模式 | `src/backend/app/admin/service/cmd/server/main.go:115`、`:119`、`:126` |
| 人事接口整组注册 | `src/backend/app/admin/service/internal/server/http.go:78` |
| 旧接口停用 | `src/backend/app/admin/service/internal/service/per_legacy_gate.go:18` |
| 预览脚本的设置 | `src/frontend/admin/vue-vben/e2e/personnel/manual.sh:107` |

### 2.2 预览时能点到哪一步

| 想试的事 | 能办到哪一步 |
| --- | --- |
| 发起入职、本人填写、核验、审批、到岗 | 按代码能走完，直到进花名册 |
| 改资料、异动、离职、合并、导入、导出、重新入职、卡住的单据 | 按代码能走完 |
| 证件自动识别 | 不能。预览没装识别软件，改为人工核对 |
| 看组织、岗位、角色 | 原脚本**没有给管理员账号**，只能看用户管理。预览子任务的补丁加了 `operator`，用它才看得到 |
| 改组织 | 最多存成草稿 |
| 给人新加业务授权 | **很可能存不上**，原因见 2.3。没有试过 |
| 开新账套、恢复默认角色、给账号关联真人 | 不能。预览运行时没有放这几份核准文件 |

### 2.3 离职和页面授权会互相卡住（G02）

这是这次新发现的，影响最大，要先由开发确认。

1. 离职要求先完成「授权来源清点」。没完成，提交离职时提示「请先完成本企业授权来源清点验收，再办理离职」。
2. 清点完成后，**每给一个人新加业务授权，都必须在服务器上先有一份对应的核准记录**。没有就整笔拒绝。
3. 核准记录要写这次请求的指纹。页面每次打开都会生成一个随机号，指纹包含这个随机号，**所以没法提前准备**。
4. 后端写好了「两位管理员补办核准」的功能，但没有接口，也没有页面，只有测试在用。

结果是：没清点，离职办不了；清点了，管理员在页面上给不了新的业务授权。给账号勾选普通角色不受影响。

| 内容 | 位置 |
| --- | --- |
| 离职前置检查 | `src/backend/app/admin/service/internal/directory/personnel_exit_issue.go:136` |
| 提示文字 | `src/backend/app/admin/service/internal/service/personnel_errors.go:106` |
| 清点后拒绝没有核准的授权 | `src/backend/app/admin/service/internal/grantbasis/write.go:119` |
| 个人授权、角色范围都走这里 | `src/backend/app/admin/service/internal/directory/access_audit.go:83`、`src/backend/app/admin/service/internal/allocation/audit.go:92`、`src/backend/app/admin/service/internal/allocation/editor_audit.go:81` |
| 页面生成随机号 | `src/frontend/admin/vue-vben/apps/admin/src/views/app/access/direct.ts:191`、`src/frontend/admin/vue-vben/apps/admin/src/views/app/opm/user/list/editor.ts:166` |
| 补办核准，只有测试调用 | `src/backend/app/admin/service/internal/allocation/source_review.go:14`、`:54` |

### 2.4 03 招聘有没有真正隔离

**有，而且是根本没有。** 不是藏起来。

| 查了什么 | 结果 |
| --- | --- |
| 菜单 | 没有招聘项 |
| 前端页面 | 没有招聘页面 |
| 接口定义 | 没有招聘接口 |
| 数据库表 | 47 个表定义里没有招聘表 |
| 后端 | 只有一句说明「未开放招聘录用转入」，见 `src/backend/app/admin/service/internal/directory/personnel_entry.go:48` |

HR 直接发起入职完整保留，不依赖招聘，见 [4.3](#m-entry)。

<a id="s3"></a>

## 3. 页面对照

后端按每个人的权限下发菜单。下面每一项都找到了对应的页面文件。

路径简写：**前端** = `src/frontend/admin/vue-vben/apps/admin/src/`，**后端** = `src/backend/app/admin/service/internal/`。下文表格都用这两个简写。

| 菜单 | 网址 | 谁能看到 | 菜单来源（后端） | 页面（前端） |
| --- | --- | --- | --- | --- |
| 组织管理 | `/app/opm/org_unit` | 有组织查看权 | `service/directory_routes.go:22` | `views/app/opm/org_unit/index.vue` |
| 岗位管理 | `/app/opm/position` | 有岗位查看权 | `service/directory_routes.go:23` | `views/app/opm/position/index.vue` |
| 用户管理 | `/app/opm/user/list` | 有用户查看权 | `service/directory_routes.go:24` | `views/app/opm/user/list/index.vue` |
| 角色管理 | `/app/permission/role` | 有角色查看权 | `service/directory_routes.go:25` | `views/app/permission/role/index.vue` |
| 工作台 | `/app/workbench` | 登录后都有。有人事待办权限时直接转到「我的待办」 | `service/workspace.go:47` | `views/app/workbench/index.vue` |
| 我的待办、我发起的、我已办理 | `/app/workbench/pending`、`/mine`、`/handled` | 有人事待办权限 | `service/per_page_menu.go:78` | `views/app/workbench/pending/index.vue` 等三个 |
| 花名册 | `/app/personnel` | 有花名册权限 | `service/personnel_routes.go:43` | `views/app/personnel/index.vue` |
| 员工入职、异动、离职 | `/app/personnel/entry`、`/move`、`/exit` | 有对应办理权限 | `service/per_page_menu.go:84` | `views/app/personnel-entry/index.vue` 等三个 |
| 资料权限 | `/app/roles/personnel-fields` | 当前在任的 HR 负责人 | `service/personnel_routes.go:55` | `views/app/roles/personnel-fields/index.vue` |
| 我的入职 | `/app/my-entry` | 有自己的入职单 | `service/per_page_menu.go:24` | `views/app/my-entry/index.vue` |
| 账套 | `/app/books` | 开了账套。菜单里隐藏，从页面顶部切换 | `service/workspace.go:59` | `views/app/books/index.vue` |
| 欢迎页 | `/app/welcome` | 只在纯目录模式、没有任何目录权限时 | `service/directory_routes.go:38` | `views/app/welcome/index.vue` |

员工详情、录入在职员工、导出、合并、批量导入、重新入职都是页面里拉出来的抽屉，没有单独网址。「卡住的单据」是「我的待办」里的一个页签。

**对不上的两处，都不影响使用：**

- **有菜单没页面。** 第一版菜单里的 `/app/personnel/detail/:ref` 没有对应页面（`service/personnel_routes.go:44`）。现在的前端固定要第三版菜单，走不到这里（前端 `transport/rest/request-api.ts:45`）。
- **有页面没菜单。** 旧页面 `/hcm/home`、`/hcm/roles`、`/hcm/accounts` 的文件还在。直接输旧网址会转到新页面，没有权限就转到工作台（前端 `router/workspace-redirect.ts:3`）。旧的修改接口会回「此操作已迁移」（`service/workspace.go:70`）。旧文件夹里有几个组件新页面还在用，**不能整个删掉**。

<a id="s4"></a>

## 4. 员工与任职

接口都省略了开头的 `/admin/v1/`。后端一栏是处理这个接口的代码位置。在后端搜过「未实现」一类的占位写法，没有找到。

### 4.1 工作台

**给谁用**：审批人、经办 HR、核对人、异常处理人。**线稿**：图 22～32。

| 能做什么 | 接口 | 后端 | 页面（前端） |
| --- | --- | --- | --- |
| 看待办、已发起、已办理，搜索和筛选 | `enterprise-personnel/approvals/desk` | `service/personnel_approval.go:100` | `views/app/personnel/approval/desk-list.vue` |
| 同意、退回、确认接收、不接收、撤回 | `enterprise-personnel/approvals/preview`、`change` | `service/personnel_approval.go:82`、`:91` | `views/app/personnel/approval/desk.ts` |
| 核对同名 | `enterprise-personnel/names/task`、`original`、`decide` | `service/per_name_review_service.go:20`、`:64` | `views/app/personnel/approval/` |
| 核实原工号 | `enterprise-personnel/old-staff/view`、`decide` | `service/per_old_staff.go:53`、`:91` | 同上 |
| 核对银行卡 | `enterprise-personnel-profile/card/reviews`、`confirm`、`return` | `service/personnel_card.go:115`、`service/per_card_confirm.go:44` | 同上 |
| 核对在职员工名单 | `enterprise-personnel-opening/detail`、`review` | `service/personnel_opening_page.go:27`、`service/personnel_opening.go:32` | 同上 |
| 核对两份档案是否同一人 | `enterprise-personnel-records/inspect`、`identity`、`review` | `service/personnel_records.go:16`、`:21` | 同上 |
| 卡住的单据：换审批人、终止审批、继续办理、终止办理、恢复查验、请人核对同名、重新分派核对 | `enterprise-personnel/approvals/candidates`、`change` | `service/personnel_candidates.go:12`、`service/personnel_approval.go:91` | `views/app/workbench/pending/blocked/` |

- **需求有、没做**：没有发现。需求写明三个菜单只放人事单据，不和组织的待办混在一起，代码是这样做的。
- **做了、有错**：事项下拉里「改入职日期」出现两次。后端用的名字是「入职改期」，选到另一个查不到任何单据（G09）。
- **多出来的**：没有人事待办权限的人仍看旧首页，里面有「我的权限范围」「可办事项」和组织流程待办，见 [5.1](#m-org)。

### 4.2 花名册、员工详情、修改资料

**给谁用**：HR、门店负责人，按资料权限看到不同的列。**线稿**：图 33、34、36、37、40。

| 能做什么 | 接口 | 后端 | 页面（前端） |
| --- | --- | --- | --- |
| 搜索、切换在职、待入职、已离职、全部 | `enterprise-personnel-daily/list` | `service/personnel_daily.go:21` | `views/app/personnel/roster-table.vue` |
| 看详情、切换公司 | `enterprise-personnel-daily/detail` | `service/personnel_daily.go:26` | `views/app/personnel/detail-drawer.vue` |
| 写备注 | `enterprise-personnel/roster/note` | `service/personnel_roster.go:49` | `views/app/personnel/detail/` |
| 看证件和银行卡照片 | `enterprise-personnel-verify/material/view`、`shown` | `service/per_verify_http.go:97`、`:123` | 同上 |
| 改手机号 | `enterprise-personnel-profile/phone` | `service/personnel_profile.go:42` | `views/app/personnel/profile/panel.vue` |
| 改姓名或证件 | `enterprise-personnel-profile/identity` | `service/per_profile_identity_service.go:22` | 同上 |
| 换银行卡 | `enterprise-personnel-profile/card/submit` | `service/personnel_card.go:57` | 同上 |

- **需求有、没做全**：岗位变动记录要写「日期、类型、从哪里到哪里、经办人」（PRD 第 741 行）。页面只写主岗或兼岗、门店、部门、岗位和日期。后端其实已经给了变动类型，页面没显示（G08）。
- **做了、需求没写**：没有发现。

<a id="m-entry"></a>

### 4.3 员工入职（含批量导入、重新入职）

**给谁用**：经办 HR、到岗确认人、异常处理人。**线稿**：图 01、10～21。

| 能做什么 | 接口 | 后端 | 页面（前端） |
| --- | --- | --- | --- |
| 看各阶段的单据 | `enterprise-personnel/entries/list` | `service/per_page_lists.go:11` | `views/app/personnel-entry/index.vue` |
| 发起入职、存草稿、继续填写 | `enterprise-personnel/drafts/entry/create`、`save`、`read` | `service/personnel_page_draft.go:26` | `views/app/personnel-entry/use-issue.ts` |
| 核对本人账号，发给员工填写 | `enterprise-personnel/drafts/login`、`issue` | `service/personnel_preparation.go:49`、`service/personnel_issue.go:15` | 同上 |
| 改用工安排 | `enterprise-personnel/drafts/arrange` | `service/personnel_preparation.go:67` | 同上 |
| 代录、改为代录、改回本人填写、当面核对 | `enterprise-personnel-verify/proxy/switch`、`save`、`upload`、`witness` | `service/per_verify_http.go:20`、`:52`、`:223` | `views/app/personnel-entry/proxy/index.vue` |
| 核验、请本人补交、提交审批、撤回 | `enterprise-personnel-verify/read`、`item/verify`、`dispute/resolve` | `service/per_verify_http.go:233`、`:208`、`:213` | `views/app/personnel-entry/verify/` |
| 确认到岗、登记没来、资料对不上通知 HR | `enterprise-personnel-arrival/inspect`、`report`、`verify`、`objection` | `service/per_arrival_command.go:12`～`:40` | `views/app/personnel-entry/arrival/index.vue` |
| 改入职日期 | `enterprise-personnel-reschedule/preview`、`submit`、`read` | `service/per_reschedule_command.go:13` | `views/app/personnel-entry/reschedule/` |
| 批量导入 | `enterprise-personnel-intake/template`、`begin`、`part`、`preview`、`confirm` | `service/personnel_intake.go:20`～`:87` | `views/app/personnel-entry/intake/` |
| 重新入职，核实原工号 | `enterprise-personnel/old-staff/prepare`、`upload` | `service/per_old_staff.go:27`、`:38` | `views/app/personnel-entry/rehire/` |
| 接手、转给有权限的 HR | `enterprise-personnel/drafts/ownership` | `service/per_ownership.go:12` | `views/app/personnel-entry/takeover.ts` |
| 按原内容重新填写 | `enterprise-personnel-reissue/reopen` | `service/per_reissue_command.go:22` | `views/app/personnel-entry/entry-action.vue` |

- **要另外准备**：证件和银行卡自动识别要装本机识别软件。没装就自动改为人工核对，不会卡住流程（`service/per_recognition_config.go:24`）。需求写明**上线前要测识别准不准，结果给你看过才能上线**，测试结果不好也不能取消这一项（PRD 第 1666 行，G07）。
- **需求有、没做**：没有发现。**做了、需求没写**：没有发现。

### 4.4 我的入职

**给谁用**：待入职员工本人。**线稿**：图 03～09。

| 能做什么 | 接口 | 后端 | 页面（前端） |
| --- | --- | --- | --- |
| 看自己的单子和进度 | `enterprise-personnel-entry/list`、`status` | `service/per_entry_http.go:13`、`:39` | `views/app/my-entry/index.vue` |
| 填写、保存 | `my-entry/read`、`save` | `service/per_self_entry.go:34`、`:58` | `views/app/my-entry/workflow.ts` |
| 上传照片 | `my-entry/photo` | `service/per_self_entry.go:286` | 同上 |
| 确认并提交、回答核对结果 | `my-entry/declare`、`answer` | `service/per_self_entry.go:63`、`:580` | 同上 |

待入职员工登录后只有这一个页面，看不到其他菜单（`service/per_page_menu.go:96`）。手机端归手机子任务，正式员工看自己资料归「我的资料」子任务。

### 4.5 员工异动

**给谁用**：经办 HR、另一位确认的 HR。**线稿**：图 41～44。图 41、43 还是旧的调薪画法，以 PRD 正文为准。

| 能做什么 | 接口 | 后端 | 页面（前端） |
| --- | --- | --- | --- |
| 看各阶段的单据 | `enterprise-personnel/moves/list` | `service/per_page_lists.go:16` | `views/app/personnel-move/index.vue` |
| 办理 9 类异动：转正、调店或调岗、晋升、调薪、临时支援、增加兼岗、结束兼岗、支援提前结束、变更用工类型 | `enterprise-personnel/moves/create` 等 | `service/personnel_move.go:11` | `views/app/personnel-move/commands.ts` |
| 看薪资前后对照 | `enterprise-personnel/moves/pay` | `service/personnel_move.go:16` | `views/app/personnel/approval/` |
| 提交、撤回、确认生效、提出取消、确认取消、转请核查 | `enterprise-personnel/approvals/change` | `service/personnel_approval.go:91` | `views/app/personnel-move/action.vue` |

- **需求有、没做**：没有发现。**做了、需求没写**：没有发现。

### 4.6 员工离职

**给谁用**：经办 HR、另一位确认的 HR、交接人。**线稿**：图 45～48。

| 能做什么 | 接口 | 后端 | 页面（前端） |
| --- | --- | --- | --- |
| 看各阶段的单据 | `enterprise-personnel/exits/list` | `service/per_page_lists.go:21` | `views/app/personnel-exit/exit-list.vue` |
| 办理离职、改日期、取消、日期延后、撤销离职、申请替代 | `enterprise-personnel/exits/issue` | `service/personnel_exit_issue.go:12` | `views/app/personnel-exit/issue.ts`、`workflow.ts` |
| 提交、撤回、确认离职 | `enterprise-personnel/approvals/change` | `service/personnel_approval.go:91` | `views/app/personnel-exit/action-dialog.vue` |
| 更新交接：更正、补充、换人、登记人工核对 | `enterprise-personnel-followup/detail`、`correct`、`note`、`reassign`、`manual` | `service/per_followup_command.go:12`～`:54` | `views/app/personnel-exit/followup.ts` |

- **有前提**：见 [2.3](#s2)。正式环境没完成清点，离职一张都提交不了（G02）。
- **需求有、没做**：没有发现。**做了、需求没写**：没有发现。

### 4.7 录入在职员工、导出、合并

| 模块 | 给谁用 | 能做什么 | 接口 | 后端 | 页面（前端） | 线稿 |
| --- | --- | --- | --- | --- | --- | --- |
| 录入在职员工 | 经办 HR，另一位 HR 核对 | 下载模板、上传、看问题行、送核、看退回的名单 | `enterprise-personnel-opening/template`、`preview`、`submit`、`list` | `service/personnel_opening_page.go:13`、`service/personnel_opening.go:22` | `views/app/personnel/opening/index.vue` | 35 |
| 导出 | 有导出权限的 HR | 选列、预览、生成、下载、看导出记录 | `enterprise-personnel-daily/export`、`enterprise-personnel/exports/progress`、`download` | `service/personnel_daily.go:48`、`service/personnel_export.go:30` | `views/app/personnel/export-drawer.vue` | 49、50 |
| 合并重复档案 | 有合并权限的 HR | 找另一份档案、对照、选保留哪份、送审、撤销误合并 | `enterprise-personnel-records/open`、`inspect`、`review` | `service/personnel_records.go:11` | `views/app/personnel/merge/panel.vue` | 38、39 |

导出文件保留 24 小时，可选的列里没有证件、银行卡和工资。三个模块都没有发现「需求有没做」或「做了没写」。

### 4.8 资料权限

**给谁用**：系统管理员指定的 HR 负责人。**线稿**：图 51～55。

| 能做什么 | 接口 | 后端 | 页面（前端） |
| --- | --- | --- | --- |
| 按公司或门店，给每个角色勾「能看」「能改」 | `enterprise-personnel-fields/read`、`preview`、`save` | `service/per_fields_service.go:21`～`:31` | `views/app/roles/personnel-fields/index.vue` |
| 查谁改过 | `enterprise-personnel-fields/history` | `service/per_fields_service.go:36` | `views/app/roles/personnel-fields/field-history.vue` |
| 指定 HR 负责人，在角色管理里 | `enterprise-personnel-fields/stewards/read`、`set` | `service/per_fields_service.go:11`、`:16` | `views/app/permission/role/steward-panel.vue` |

指定 HR 负责人这一页没有画过线稿，代码做了。这不是缺口。

<a id="s5"></a>

## 5. 组织与权限

这部分没有单独的线稿编号，依据是 [01 整改需求](../../../docs/prd/modules/ORG-01-组织与权限界面整改-v0.2-prd.md)和[平台需求](../../../docs/prd/modules/PLAT-公共平台与权限体系-prd.md)。

<a id="m-org"></a>

### 5.1 组织

**给谁用**：组织维护人、系统管理员。

| 能做什么 | 接口 | 后端 | 页面（前端） |
| --- | --- | --- | --- |
| 看组织树，按日期看，搜索 | `enterprise-org/visible-tree`、`tree` | `service/enterprise_org.go:54`、`:24` | `views/app/opm/org_unit/org-panel.vue` |
| 新增下级、更名、设置负责人、调整上级、合并、停用 | `enterprise-org/intent/preview`、`apply` | `service/enterprise_org.go:66`、`:76` | `views/app/opm/org_unit/intent-drawer.vue` |
| 组织变更的待办、审批、固定审批规则 | `enterprise-workflow/desk`、`rules`、`change`、`save-rule` | `service/enterprise_workflow.go:39`～`:109` | `views/app/workflow/workflow-desk.vue` |

- **改不成（G04）。** 每次变更都要对照服务器上的组织核准文件。文件没放，系统提示「需独立审批，缺少有效规则或材料时仅可暂存草稿」，只能存草稿。预览和现在的正式部署草稿都还没有这份文件。
- **找不到待办（G03）。** 组织变更的待办、审批规则都在旧首页上。一个人只要有人事待办权限，首页就被「我的待办」顶替，再也进不去。组织页上的「查看工作台原单」也会把人带到人事待办。**绕开的办法**：管组织的人用一个没有人事权限的账号。

| 内容 | 位置 |
| --- | --- |
| 首页被顶替 | 后端 `service/per_page_menu.go:77`～`:79` |
| 组织待办只挂在旧首页 | 前端 `views/app/workbench/index.vue:296` |
| 组织页的链接 | 前端 `views/app/opm/org_unit/intent-drawer.vue:357` |
| 没有核准文件就不能直接改 | 后端 `directory/org_policy_check.go:17`、`directory/org_intent.go:52`、`directory/org_source.go:57` |

### 5.2 岗位

**给谁用**：岗位维护人。能搜索、按组织看、新增、编辑名称、编码、类型、所属组织、编制人数和状态。

| 接口 | 后端 | 页面（前端） |
| --- | --- | --- |
| `positions`，查、增、改 | `service/directory.go:93`～`:110` | `views/app/opm/position/index.vue`、`views/app/directory/directory-page.vue` |

职级、编制按月核定、组织架构图属于后面批次，没有做，不算缺口。岗位正在被人事单据使用时，提示却说「本组织仍有人事单据」，指错了对象（见第 6 节）。

### 5.3 用户

**给谁用**：系统管理员、用户维护人。

| 能做什么 | 接口 | 后端 | 页面（前端） |
| --- | --- | --- | --- |
| 搜索、按组织看、新增、编辑 | `users`、`enterprise-users/editor`、`editor/preview`、`editor/apply` | `service/directory.go:120`、`service/enterprise_users.go:47`～`:67` | `views/app/opm/user/list/user-drawer.vue`、`user-business.vue` |
| 关联真人、换绑、解绑、启停、增减和交接管理员 | 同上 | 同上 | `views/app/opm/user/list/identity-fields.vue`、`user-business.vue` |
| 给角色范围和期限 | `hcm/allocations`、`hcm/allocations/preview` | `service/allocations.go:32`、`:51` | `views/app/opm/user/list/user-scopes.vue` |
| 个人授权、授权模拟 | `enterprise-access/panel`、`preview`、`apply`、`simulate` | `service/enterprise_access.go:10`～`:40` | `views/app/access/access-drawer.vue` |
| 当面发放激活凭据 | `enterprise-personnel-activation/issue`、`result` | `service/per_activation_http.go:49`、`:436` | `views/app/opm/user/list/my-entry-issue.vue` |

- **要先放名单（G05）**：可选的真人来自服务器上的人员核准名单。名单没放，候选是空的。账号没有关联真人，就不能给业务授权。
- **需求有、没做全（G11）**：需求要能按账号、组织、岗位、角色、状态筛选（平台需求第 318 行）。页面只有姓名或登录名搜索和组织树。
- **入口难找（G12）**：发放激活凭据藏在「查看激活结果」按钮里面。
- 关联真人时直接显示内部人员编号，普通管理员看不懂（前端 `views/app/opm/user/list/identity-fields.vue:53`）。

### 5.4 角色

**给谁用**：系统管理员。

| 能做什么 | 接口 | 后端 | 页面（前端） |
| --- | --- | --- | --- |
| 新建、复制、编辑、启停、归档、删除 | `enterprise-roles`、`preview`、`apply` | `service/enterprise_roles.go:22`～`:45` | `views/app/permission/role/role-workspace.vue` |
| 编辑模板、恢复默认模板 | `enterprise-roles/template`、`template/preview`、`template/apply` | `service/enterprise_roles.go:58`～`:73` | `views/app/permission/role/template-editor.vue` |
| 看成员、改成员范围 | `hcm/allocations` | `service/allocations.go:32` | `views/app/permission/role/role-members.vue` |

- 恢复默认模板要服务器上有模板核准文件，没有就办不了（G13）。
- 成员范围的保存受 2.3 影响（G02）。

### 5.5 账套

**给谁用**：能进多个账套的人、系统管理员。从页面顶部切换。只有一个账套时不显示切换，这是需求要求的。

| 能做什么 | 接口 | 后端 | 页面（前端） |
| --- | --- | --- | --- |
| 看、切换 | `books`、`books/select` | `service/books.go:19`、`:53` | `views/app/books/book-switch.vue`，挂在 `layouts/basic.vue:19` |
| 开新账套 | `books` | `service/books.go:40` | `views/app/books/` |

开新账套要服务器上有核准文件（G13）。只用一个账套时用不到。

### 5.6 登录和首次激活

**给谁用**：所有人。

| 能做什么 | 接口 | 后端 | 页面（前端） |
| --- | --- | --- | --- |
| 账号口令登录、退出 | `login`、`logout` | `service/platform.go:129`、`:145` | `views/_core/authentication/login.vue` |
| 首次激活，自己设密码 | `personnel-activation/consume` | `service/per_activation_http.go:235` | `views/_core/authentication/my-entry-activation.vue` |

- **没有改密码，没有忘记密码，管理员也不能重置（G01）。** 忘记密码的入口是关着的（`login.vue:47`），右上角个人菜单是空的（`layouts/basic.vue:23`）。后端只有两处能设密码：新建账号时，和首次激活时。
- 需求文档也没写改密码和重置，**要先补需求**。
- 飞书登录只能解决一部分。第一次绑定飞书仍要输入一次口令，忘了口令就绑不上。飞书登录归飞书子任务。

### 5.7 操作审计

需求里有「系统管理 → 操作审计」，能按时间、对象、事件查谁改了什么（平台需求第 331 行）。**没有菜单，没有页面，也没有查询接口（G06）。** 后端在授权等操作时会写记录，只是没有地方看。

<a id="s6"></a>

## 6. 影响使用的文字

没有发现「开发中」「敬请期待」这类占位文字，也没有发现中文界面里残留英文。列表的空状态和出错提示都有。下面是看不懂或会误导人的地方，语言包都在前端 `locales/langs/zh-CN/`。

| 序号 | 现在的写法 | 问题 | 建议 | 位置 |
| --- | --- | --- | --- | --- |
| 1 | 查看激活结果 | 发放激活凭据藏在里面 | 改成「激活账号」 | `myEntry.json:177` |
| 2 | 改入职日期，出现两次 | 选错一个查不到单据 | 去掉一个 | `views/app/personnel/approval/registry.ts:75` |
| 3 | 本组织仍有人事单据需要核实 | 在岗位页也这样提示 | 岗位页说「这个岗位」 | `views/app/directory/locales.ts:59` |
| 4 | 本账套尚未授予该事项的发起或接收权限 | 实际多半是核准文件没放 | 说明「组织变更还没有开通，请联系系统管理员」 | `views/app/opm/org_unit/intent-labels.ts:44` |
| 5 | 需独立审批，缺少有效规则或材料时仅可暂存草稿 | 不知道缺什么、找谁 | 说明缺组织核准资料，找谁补 | 后端 `directory/org_intent.go:52` |
| 6 | 请先完成本企业授权来源清点验收，再办理离职 | HR 看不懂，也做不了 | 「离职功能还没开通，请联系系统管理员」 | 后端 `service/personnel_errors.go:106` |
| 7 | 原审批步骤已停用，请重新发布审批规则 | HR 没有这个页面 | 「审批规则已变，请联系系统管理员」 | 后端 `service/personnel_errors.go:118` |
| 8 | 密码长度为 12 至 72 字节 | 普通人不懂「字节」 | 「12 到 72 个字母和数字」 | `myEntry.json:171` |
| 9 | 每份不超过 20 MiB | 单位少见 | 「20 MB」。线稿说明要求写 MiB，要一起改 | `myEntry.json:45` |
| 10 | 独立处置人、独立入职处置人 | 不是页面上出现过的角色名 | 「没有参与这张单子的异常处理人」 | `personnelEntry.json:65`、`:67` |
| 11 | 例外退回，别处叫「终止审批」 | 同一个动作两个名字 | 统一成「终止审批」 | `personnel.json:162`、`personnelBlocked.json:88` |
| 12 | 改期没办成，别处叫「改期受阻」 | 同一个状态两个名字 | 统一成「改期没办成」 | `personnel.json:34`、`personnelRoster.json:39` |
| 13 | 旧尝试已关闭、按实送审 | 像内部说法 | 「之前那次已确认没有办成」「按实际日期重新提交」 | `personnelBlocked.json:71`、`:74` |
| 14 | 补记核查结果、须经办补核 | 不知道要做什么 | 「补写核查情况」「要经办 HR 再核一次」 | `personnelExit.json:98`、`:172` |
| 15 | 业务回执单号、回执依据 | 不知道填什么 | 加一个填写例子 | `personnelExit.json:146`、`:147` |
| 16 | 获批并封存原单后按新安排确认 | 难懂 | 「批准后原单作废，按新单确认」 | `personnelExit.json:126` |
| 17 | 核对标记缺失或不符时 | 不知道标记是什么 | 说明看哪一项对不上 | `personnelMerge.json:62` |
| 18 | 已受理，请查原单；只重传未受理的行 | 不知道去哪查 | 「这一行已经导入过，请到员工入职里找」 | `personnelIntake.json:42`、`:57` |
| 19 | 通用权限数、授权项、系统保护 | 管理员也要猜 | 「功能权限」「可以做的事」「系统自带，不能改」 | `views/app/directory/locales.ts:77`～`:83` |
| 20 | 主动复核 | 按钮作用不清楚 | 「重新检查」 | `views/app/workbench/index.vue:34` |

<a id="s7"></a>

## 7. 要更正总方案的地方

1. **补上授权和离职互相卡住的问题**（G02）。这会影响「按角色登录」的验收，要排在团队试用之前确认。
2. **预览不是什么都能办。** 总方案写「可以点、可以办」，要加上：组织变更只能存草稿，新加业务授权很可能存不上，开账套、恢复默认角色、关联真人、自动识别不能办。
3. **「写入关闭」不是开关。** 预览里写入是开的，写进虚构资料库。
4. **部署前要准备几份核准文件**：组织、人员、授权、角色模板、账套、识别软件。部署草稿列了文件名，但没说缺了会怎样。审批规则、算薪资料和锁定期也没有页面，只能由技术人员用命令配置，这是需求里定好的。
5. **登录要加上改密码和重置密码**（G01），需求也要补。
6. **管组织和管人事要分账号**，直到 G03 修好。这也影响模拟名单怎么配。
7. 总方案的页面清单要加上「操作审计没有页面」。

<a id="s8"></a>

## 8. 没核实的和归别人的

**没核实：**

- 没有启动过软件。页面能不能打开、按钮点了会不会报错，都没有试。
- 2.3 的推断没有跑过。清点在空库新装时由谁来写、新建企业会不会自动算清点过，没有查到底，要开发确认。
- 预览里的虚构企业是否已清点。离职在预览里设计成能办，所以推断已清点，授权会被拒绝。
- 验收记录里两名新增用户打开详情被拒绝（403），原因没有查（G15）。

**归别的子任务，这里不展开：**

| 内容 | 归属 |
| --- | --- |
| 飞书登录、手机适配 | 飞书和手机子任务 |
| 在职员工的「我的资料」页，不显示工资和证件 | 我的资料子任务 |
| 第二轮 122 条没验完，已记录的异常 | 缺陷子任务，见[阶段结果](../../747285/第二轮复测阶段结果.md) |
| 核准文件怎么放、怎么备份 | 部署子任务 |
| 预览里加管理员账号 | 预览子任务 |
