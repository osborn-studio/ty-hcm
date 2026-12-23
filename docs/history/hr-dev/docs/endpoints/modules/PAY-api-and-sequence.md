> 历史开发版本，仅供需求、设计与交付追溯。原样本、环境和内部附件不随包。状态按原文时点，不能据此判断本次源码已实现或通过验收。

# PAY 接口与月结接续

本机 Holo 按[四角色与权限范围](../../PRD/docs/prd/四角色与权限范围.md)授权。`GET /admin/v1/roles` 返回四个可分配角色，`GET /admin/v1/permissions` 提供权限目录，系统管理员用 `PUT /admin/v1/roles/{id}` 和 `permissions` 更新掩码保存。工资工作台按 `GET /api/v1/payroll/scopes` 重读实际动作和范围。下文的经办及审批称谓指业务职责。

适用提交分支 `项目组/payroll-first`。接口由 Go/Kratos 实现，通过 Vue/Vite 及 Nginx 同源访问。以 [数据流设计](../../dataflow/modules/PAY-db-and-flow.md) 和 RFC 01 任务 0007–0011 为依据。

## 会话与命令

[薪酬的访问权限、环境与日志](PAY-access-and-logs.md) 列出角色、字段边界、放行与实测范围。账套、版本、批次分页、明细与核差下载均在业务事务内复核会话。试点下单月版本和批次访问缺当月数据放行时返回 `422 PAY_NOT_OPEN`，跨月分页只计算有权且已放行的月份。

### 统一管理端登录与访问

Vben 从 `/admin/v1/login` 建立 Go Wind Admin 会话，使用平台刷新和退出协议。薪酬请求通过同源 `/api/v1/payroll/` 发送当前平台访问令牌。集成进程只挂接 PAY 的业务路由，不开放底座的第二登录与示例记录。服务端验证平台用户、租户、有效角色、权限、主体绑定和业务范围，当前访问码只允许发起请求。无效会话返回 401，无有效业务授权拒绝访问。跨范围访问具体文件可返回 404。授权要求见 [权限说明](PAY-access-and-logs.md)。

批次查询 `GET /api/v1/payroll/scopes/{scope}/batches?period=2026-12&limit=100` 的 `items[]` 可包含 `summary`。字段 `people` 为当前投影的计薪人数，`gross`、`net` 为最小货币单位的十进制字符串。无读取权限、未试算、试算有问题或缺少计薪依据时不能根据空字段推断零。仅汇总可见且同币种的已锁薪正式原批，人数按批次合计为人次。门店授权不下发整批薪酬摘要。

更正的试算视角按本次净差呈现，`baselineStale=true` 时须从原确认工资重新核对，原复核无法继续锁薪。财务获得的确认累计值无此标志，不能加回原工资。继续查询按服务返回的 `nextCursor`，不是按页数拼接。兼岗人的业务按钮按当前工作职责收敛，服务端仍独立执行权限和状态检查。

### 独立回归接口

API 前缀为 `/api/v1`。`POST /auth/login` 接收 `username`、`password`，响应令牌及主体。`POST /auth/logout` 撤销当前会话，其余设备会话按发放记录处理。账套授权始终由服务端读取。薪酬响应的金额以最小货币单位的十进制字符串传输，日期保留业务时区含义，工资编号按字符串传输，工作区间左闭右开。列表包裹为 `{"items":[]}`。

下表相对 `/api/v1/payroll/scopes/{scope}`。先调用 `GET /api/v1/payroll/scopes` 查询获权范围。`permissions` 中空字符串表示整账套，门店权限以店号表示。

| 方法与路径 | 请求要点 | 数据与约束 |
| --- | --- | --- |
| GET `/versions?kind=source&period=2026-12` | `plan`、`source`、`template`，可选 `limit`、`cursor` | 返回 `items`、`pageSize` 及可选 `nextCursor`。默认每页 100，按修订号倒序、记录号升序续查，授权、范围或类别变更后旧游标失效。申请人与相应审批人可按权限读正文，经办和复核使用摘要 |
| GET `/versions?view=pending-count&kind=source&period=2026-12` | 仅整账套 `approveSource`，需当月数据放行。`view,kind,period` 各填一次，禁止附带 `limit` 或 `cursor` | 仅返回 `{"pendingCount":0}` 形式的非负整数计数。按账套和工资月统计所有待复核计薪来源版本，包含本人提交的版本。数量表示整账套待办，实际审批仍须由其他自然人办理。无版本正文、金额、人员或分页字段 |
| GET `/batches/{id}/exports/options?revision=1&kind=payslip` | 已锁薪批次与确认修订，类型为 `payslip` 或 `store` | 整账套财务获得与个人打印相同的累计雇佣、工号和姓名。整账套门店导出人员获得当次处理的交接门店，受限门店沿用自身授权范围。两种查询都不返回工资金额。预览及出件重新鉴权 |
| GET `/funding-options?period=2026-12` | 账套与工资月 | 整账套 `finance`、`funding` 或 `fundingApprove`，按当前确认的雇佣归属返回可办理的批次和员工。只有资金经办或审批可拿到可匹配的正向应发项目。无金额、账号、自然人或计薪底稿 |
| GET `/cost-templates?period=2026-12` | 账套与工资月 | 有成本汇总权时查询本期现行批准模板，仅含 `key` 和 `name`。非演练账套同步核验财务签认与版本摘要，生成集团文件时另核所有被覆盖账套的签认及模板兼容性 |
| POST `/versions` | `commandId,kind,key,period,body` | 提交草稿，返回 `id,revision,state`。来源正文可引用清洁文件预检 `importIds` |
| POST `/versions/{id}/review?kind=plan` | `commandId,decision,reason` | 独立自然人审批/reject。同对象按版本生效，旧版继续引用于历史快照 |
| POST `/sources/selection-preview` | `period,body`，其中正文与计薪来源版本使用同一结构 | 整账套来源经办及独立复核权限下，合并已封存导入与原始候选。返回 `ready,groups,staleGroupIds`，列表含精确候选编号、区间、单位、核定状态、原表来源及待核原因 |
| GET `/salary/roster?period=2027-01` | 必填工资月，可选 `summary=1` | 按获批计薪来源、实际雇佣和生效标准批量读取月内定薪依据、历史和去重数。仅整账套来源经办或来源复核可用，摘要只返回 `counts` |
| GET `/salary/versions?period=2027-01&kind=standard` | `standard` 或 `profile`，可选 `key` | 核权回读薪档和个人档案的当前版及历史。薪档按有效区间复用，个人档案按稳定雇佣和工资月查询 |
| POST `/salary/preview` | `period,kind,key,expectedRevision,body` | 预检当前批准版及名单依据，预览合同片段采用的档案、标准和对应金额。预览保持只读 |
| POST `/salary/versions` | 预览字段和 `commandId` | 按当前批准修订送审，首版填写 0。标准正文填写薪档名称、币种、有效期、费率和核定依据。个人档案引用已批准名单、稳定人员及完整片段。每段绑定一个已签标准版本或明确的个人费率，并填写合同引用 |
| POST `/salary/versions/{id}/review?kind=profile` | `commandId,expectedRevision,decision,reason` | 独立自然人处理所选待复核修订。批准前再次验证当期有效名单、合同片段与标准版本 |
| GET `/salary/import-template?period=2027-01&format=staff` | 复用已放行月份、原定调薪整组权限 | 中文九列工作簿（历史引用）。工号填文本，原档案版本为非负整数，日期截止日不含，币种为人民币或港元。月薪与时薪只填一项，以元计、小数最多两位。未知、重复或空格式均返回 400。未传格式仍取原表 |
| GET `/salary/import-template?period=2027-01` | 已放行月份 | 下载 11 列 XLSX。首表每段一行，最多 1,000 行数据。标识用文本，日期为左闭右开，费率按币种最小单位填写。薪档版本与个人费率二选一 |
| POST `/salary/imports?period=2027-01&rosterVersion=…` | XLSX 原件，`X-Command-Id` | 预检并留档，同一账套、月、名单版本与文件摘要复用原回执。按雇佣归并不相邻的片段，一段出错拦下该雇佣，保留物理行号。预检通过后仍须送审 |
| GET `/salary/imports?period=2027-01`、`/salary/imports/{id}`、`/salary/imports/{id}/original` | 经办或复核权限，逐次核对数据放行 | 分别回读最近 100 批、逐雇佣预检与当前复核状态、经摘要核验的原件。原件下载记审计 |
| POST `/salary/imports/{id}/stage` | `commandId,employmentId,digest` | 单次送审一份完整雇佣档案，重复请求返回原版本。同基准已待批、名单或实际费率变化阻断新送审。复用 `/salary/versions/{id}/review?kind=profile`，上传者和送审者均不得复核。修正后可只重交失败雇佣 |
| GET `/import-templates/{kind}` | 来源、历史、期初观察、资金回执和支付期初 `fundingOpening` | 真实 XLSX，列头与预检一一对应 |
| POST `/imports?kind=source&period=2026-12` | Binary XLSX，`X-Command-Id`。可给 `expectedTotal`（分） | 摘要、行号、合计、字段问题和公式缓存参考。相同文件按内容回读。收款回执及期初预检保持待核 |
| GET `/imports/{id}` | 预检编号 | 权限和账套范围重查。批准来源引用无问题的工资来源或历史对照预检。普通来源正文中的手填行附加 `documentDigest` 或 `documentRow`，在选择预览和版本提交返回 400。引用的工时、奖金原件或预检行不符返回 409 |
| GET `/imports/{id}/original` | 预检编号 | 同账套授权及当期数据放行后回读封存工作簿，返回实际文件摘要 |
| GET `/imports/{id}/issues` | 预检编号 | 以 CSV 下载原表行号、模板字段、问题代码和处理提示。每次按导入用途校验当前账套权限及当期放行，并记录取件审计。报告固定标识第一工作表，省略上传表名、单元格值、公式及缓存 |
| GET `/batches?period=2026-12&limit=20` | 默认 20，最多 100，续查传 `cursor` | `items` 按创建时间、批次号倒序，仍有后页才返回 `nextCursor`。经办、复核及确认按授权查阅。财务及成本仅看获权确认批。游标与账号、自然人、工资月筛选、账套及授权绑定，失配返回 400，已撤权返回 403 |
| GET `/batches/options?period=2026-12` | 整账套 `operate`、当期 `data` 放行 | 返回本期全部已批准的普通建批选项 `items[{kind,key,id,version,label?}]`。`label` 只作展示，方案取业务编号、业务版本和左闭右开有效期，模板取名称，来源取登记时间（时间戳转 UTC，旧日期保留原日）。无法核实时省略，按完整原键和修订显示。不替代原键和版本 ID，不参与审批证据及摘要。更正工作簿专用来源走原流程 |
| POST `/batches/preflight` | 正式或影子批的期间、用途、三个业务键及 `planVersionId,sourceVersionId,templateVersionId` | 与候选查询同权限。返回法人、工资组、方案有效期覆盖、启用项数、期间内外人数及异常日期数，`people` 按雇佣列出交接店、工作店、成本分摊、有效期、薪档修订和待核原因。预检无需命令号 |
| POST `/batches/preflight/issues.csv` | `batch,digest`，分配预演另传原 `rules` | 整账套经办用预检的 `checkDigest` 或分配预演的 `digest` 下载全部问题。服务端重读原件及最新批准状态，核对摘要，返回 UTF-8 BOM CSV、文件名、`X-File-SHA256` 并登记取件审计。预检条件已变或无问题返回 409，撤权返回 403 |
| POST `/batches/assignment-preview` | `batch` 采用预检输入，`rules[]` 每行含 `target,targetId,planVersionId` | 整账套经办预演。`store` 匹配交接店，`employment` 匹配稳定雇佣。返回 `ready,changed,unchanged,blocked,people,groups,digest`，人员含区间、工作店、原方案及最终方案版本、从 1 开始的命中行和采用行。未命中沿用建批所选公司默认方案 |
| POST `/batches/assignments` | `batch,rules,digest,reason,commandId` | 经办提交分配。服务端重算，依据已变或存在未决冲突时返回 409，成功返回申请号和 `pending` |
| GET `/batches/assignments?period=2026-12`、`/batches/assignments/{id}` | 整账套 `operate` 或 `review` 和当期 `data` 放行 | 列表含当前人是否为经办人 `mine`。详情包含原申请、预演快照、方案选项、申请理由、复核意见、撤回理由和组批关联。详情另含可选的 `templateOption`，只按申请内原模板版本及冻结摘要解析 `kind,key,id,version,label?`。原版已替代仍可回看，摘要缺失或不符则省略，名称不可读可仅返回原键和版次。不向 `options` 或预演摘要追加模板。`batches[].state` 标识子批实际状态，`canWithdrawRemaining` 指示是否可单独撤回剩余未结批次。无薪资金额或银行字段 |
| POST `/batches/assignments/{id}/actions/{action}` | `commandId,reason`，建批可省略理由 | 非本人复核人 `approve/reject`。原经办 `create` 仅从已批准状态一次生成每个非空方案的批次。原经办 `withdraw` 可撤回待批、已批准或所有子批尚可撤回的分配。部分已确认且其他批次均可撤回时，由原经办使用 `withdrawRemaining` 并说明理由，申请状态变为 `partiallyWithdrawn`。已撤回子批保留历史，状态为 `assignmentWithdrawn` |
| POST `/batches` | `commandId,period,workStart,workEnd,paymentPeriod,statutoryPeriod,purpose,parentId,planKey,sourceKey,templateKey`。页面同时提交预检使用的三个版本 ID | `regular` 正式、`shadow` 影子、`correction` 更正。更正必须关联已确认的原批。旧客户端可省略全部三个版本 ID，部分传入返回 400，版本失效或与当前批准版不一致返回 409。授权有效时原命令重放回读同一草稿回执 |
| GET `/batches/{id}?revision=1` | 可选历史版本 | 有权者回读版本、冻结快照、试算结果、差异和确认数据。整账套经办、复核及确认岗可读所选修订的 `current.history[]`。原分配换版时，整账套经办及复核岗可读 `assignmentIssue`。详见[办理记录与换版](#工资办理记录与分配换版)。经办、复核及确认权限可从 `current.trialJobState` 回读本修订队列状态，并从 `current.trialFailureCode` 回读终止原因 |
| GET `/batches/{id}/reconciliation.csv?revision=1` | 可选已试算修订，缺省当前 | 经办、复核及确认权限可下载该修订的对照结果和复核凭据，附复核归因。回读当前数据放行、金额状态、文件摘要和下载审计 |
| POST `/batches/{id}/actions/{action}` | `commandId,expectedRevision,reason`。批准时对每条非零差异提交 `resolutions`，每项含 `employmentId,itemCode,sourceId,category,note` | `trial` 排队，`submit`、`approve`、`reject`、`withdraw`、`confirm`、`publish` 严格检查权限、状态和修订。归因缺失、无效或差异项重复时，批准返回 422 |
| GET `/batches/{id}/actions/{action}/commands/{commandId}` | 原动作及原命令编号 | 原发起人按现行权限回读已提交回执的 `id,revision,state`。作用域、人员、批次、动作及命令号均须匹配。没有已绑定回执时返回 404。查询不执行原动作 |
| GET `/batches/{id}/tasks` | 回读内部工作项，返回 `id,kind,state,confirmationRevision,revision,period,createdAt,updatedAt` | 确认事务创建付款、工资单、税供款、成本四项。可选 `evidence` 回读当前授权内的业务凭据，外部付款和申报办理按 `externalStatus` 分开显示 |
| GET `/batches/{id}/exports/preview` | `revision,kind,storeId,employmentId`，筛选与对应文件类型相同 | 回读获权确认版的实际模板、保护方式、页签、行数、明细条数及合计。门店 XLSM 另带 `format=xlsm`。金额以分传输，待核为 `null`。预览为只读请求 |
| GET `/batches/{id}/exports` | 可选 `limit`（1–100，默认 25）、`cursor`（沿用上一页的 `nextCursor`） | 按同一已确认批次回读当前有权的导出作业及文件，返回 `items` 及可选的 `nextCursor`。条目与状态接口同结构。各类型及门店权限先于分页生效 |
| POST `/batches/{id}/exports` | `commandId,expectedRevision,kind,storeId,employmentId`，可附预览回执的 `previewDigest` | 将 `total`、`store`、`cost`、`payslip`、`reconciliation` 加入持久队列。预览摘要与账套、确认版、模板、格式及筛选不符时返回 409。返回任务编号、冻结确认修订及状态，门店 XLSM 另带 `format=xlsm` |
| GET `/exports/{id}/status` | 按该文件实际类型、账套和门店核权 | 回读 `queued`、`running`、`ready`、`blocked`、`failed` 或 `expired`，含申请时间和模板。门店 XLSM 另带 `format=xlsm`。文件就绪后带回摘要、生成审计时间及到期时间 |
| GET `/exports/{id}` | 会话与对应文件权限 | 返回实际 XLSX 或 XLSM 及 `X-File-SHA256`。下载重查授权、有效期和实际文件摘要 |
| GET `/payslips?period=2026-12` | 员工自己的当期视图 | 只读本人当前发布的工资单，展示项目及规则依据 |
| GET `/payslip-notices?period=2026-12` | 本人已撤回或停用的通知 | 当前数据放行期间返回批次、雇佣、工资月、确认修订、通知状态和可证更新时间。员工仍可按该通知所属批次办理异议 |
| GET `/batches/{id}/payslip-publications` | 发布角色按批查看，按 `keyword` 匹配获准查看的确认姓名、工号，`employmentId` 单人精确查询优先。先筛选再按 `offset` 分页，每页 50 条 | 姓名和工号仅从授权的原确认名单按身份匹配，不从当前人事档案补录。返回通知及工资确认各自的修订、发布时间和状态。精确查询包含通知动作、操作人、原因和审计时间 |
| POST `/batches/{id}/payslip-publications/{employment}/actions/{action}` | `withdraw` 或 `republish`，传 `commandId,expectedRevision,reason`。修订为个人通知修订 | 撤回只移除个人金额的员工端读取资格。重发要求对应工资确认仍为当前有效版本且当期已准发布。原发布记录、异议和下游工作项继续保留 |
| GET `/disputes`、POST `/payslips/{batch}/{employment}/disputes`、POST `/disputes/{id}/resolve` | GET 可选 `period`，本人入口传 `view=mine`。提报填 `project,message`，复核填 `reason` | 按工资月、数据放行和角色过滤后返回。本人入口按实际自然人过滤，适用于兼任复核的员工。经办及复核可回读授权账套。结案需独立薪酬复核权限并记录执行人审计。按该张工资单原发布的自然人核对，兼任复核的本人及其别名账号不得结案 |
| GET `/closures?period=2026-12`、POST `/closures` | 子域 `wages`、`tax`、`contributions`、`finance`。写入含版本、操作理由和可选 `subjectId` | 按整账套职责授予 `closeWages`、`closeTax`、`closeContributions` 或 `closeFinance`。原 `close` 可管理四域，`finance` 可只读四域。提供 `subjectId` 时以对象关账修订写入 |
| GET `/closures/objects?period=2026-12&kind=finance` | 可加 `subjectId` 精确查询当前对象及初始修订，省略时返回已办理对象的当前记录 | 工资使用常规批次编号，财务使用已确立资金义务的雇佣编号，税务和供款使用地区核定记录或其稳定根编号。返回规范化对象编号、类型、对象状态、修订及期间状态 |
| GET `/funding/{employment}?period=2026-12` | 已确认应付、已结、占用、可办理余额及 `overpaid`、`uncoveredOccupied`、`priorPaymentPending`、`openingPending` | 财务权限。同一雇佣跨工资组时，整组授权须覆盖所有参与组的财务查看或资金经办职责。未解除的占款和实际已结分别核算，待核标志指明新付款暂缓 |
| POST `/funding/prior-payment` | `commandId,employmentId,period,externalRef,amount,reason,paymentDate`，可附 `match` | 工资已确认的财务经办登记 `pending_match`，附完整有效依据时为 `pending_review`。工资确认前须一起提供 `sourceId,sourceRevision`，且不能附 `match`。实际付款日 `YYYY-MM-DD`，按香港和内地业务日校验。旧命令保留原回执 |
| GET `/prior-payments/registration-options?period=2026-12` | 确认前登记可选名单 | 整组资金经办。只返回当期有效且身份一致的已批准计薪名单中的候选任职、工号、姓名、`sourceId,sourceRevision`。提交时重查 |
| GET `/prior-payments?period=2026-12` | `employmentId`、`externalRef` 和 `state` 在分页前精确筛选。兼容 `subject` 匹配任职或凭证编号，不能同前两个筛选混用。`offset` 从零开始 | 整账套资金经办或复核，待办优先。返回 `items` 每页至多 50 条，`hasMore` 表示可继续，`people` 为预登记人员筛选项。原登记见 `registration`。不返回预登记名单的员工自然人关联键 |
| GET `/prior-payments/{id}/match-options` | 待匹配凭据的工资确认及原应发项目 | 限资金经办。与当前可发薪工资分开。按本账套本任职查原确认及后续更正。首次确认前可返回空列表 |
| POST `/prior-payments/{id}/match` | `commandId,expectedRevision,match`。关联 `batchId,batchRevision,instructionRef,currency,evidenceSha256` 及至多 100 条 `allocations[]` | 每条填 `obligationId,itemCode,amount`。仅匹配同实际雇佣、期间和币种的已确认正项义务，分摊合计等于凭据金额，累计分摊受历史确认额约束 |
| POST `/prior-payments/{id}/review` | `commandId,expectedRevision,decision,reason` | 复核人为独立自然人。`approve` 只处理已匹配凭据，事务内登记 `posted` 及已结金额。`reject` 关闭待办并保留原编号和依据 |
| GET/POST `/funding-openings` | GET `period` 和可选 `employmentId`。POST `commandId,period,employmentId,importId,reason` | 整账套资金经办上传清洁的 `fundingOpening` 工作簿并送审。经办和资金复核可回读封存摘要、原指令、修订和核结证据 |
| POST `/funding-openings/{id}/review` | `commandId,expectedRevision,decision,reason` | 独立资金复核 `approve` 或 `reject`。批准在同一事务中登记原已结及占款 |
| POST `/funding-openings/{id}/reconcile` | `commandId,expectedRevision,instructionId,action,amount,receiptRef,evidenceSha256,occurredOn,reason` | 独立资金复核以新证据按原指令核结 `settle`、释放 `release` 或退款 `refund`。回执编号在同雇主的资金入口间防重 |

`POST /sources/selection-preview` 检出同一核准金额凭证关联多个原义务时返回 `kind=cash_evidence`、`status=blocked`、`ready=false`。整组候选只供核对，修正义务映射后重新预览。直接申请未处理的来源返回 422。`POST /batches/{id}/actions/confirm` 检出其他批已确认的重叠基础工资时返回 409 `PAY_BASE_PAY_OVERLAP`，同一金额凭证跨义务重复采用时返回 409 `PAY_CASH_EVIDENCE_REUSE`。冲突批保留原审批状态，经办按原批核对、撤回或更正。

同一作用域、账号及命令号、参数重复提交会按当前授权回读原结果。参数变动返回 HTTP 409。源、模板或确认累计变化也返回 409，需按当前依据重算。未登录 401，权限不足 403，当前范围内记录不存在 404，缺依据及未开放规则 422。错误响应含请求号。业务数据和凭据只在受权读取的业务记录内保留。

工资批动作响应中断时，可用原账套、批次、动作及命令号查询是否已提交。未查到回执时仍需核对批次状态。回读返回原处理修订和当时结果，现行状态从批次详情读取。早期未绑定动作的命令仍按原请求参数重放回执。

试算作业状态为 `queued`、`running`、`done` 或 `failed`。基础快照损坏或与批次范围不符记 `invalid_snapshot`，三次领取均因租约超时而中断记 `attempts_exhausted`。缺业务依据随正常试算的逐项问题回读。失败后，经办按当前修订重新试算会生成新修订，失败修订和原命令回执可按原编号查询。历史失败没有可证明原因时保留待核，损坏原快照保持封存。

历史工资模板在原九列后增加 `metric,state`，原九列工作簿仍可读取。薪项填写 `itemCode`，合计填写 `metric`。汇总口径为 `gross`、`deduction`、`net`、`employer`、`cost`。已核金额用整数，明确零填 `0`。未核和不适用时留空，原公式与缓存供核对。预检的控制合计仅汇总实际薪项行。

如需分店核对，同一雇佣使用 `metric=cost:A1` 等附加行，`A1` 为受益门店编号。汇总行仍用 `cost`，`itemCode` 留空。分店行不计入薪项控制合计。以分摊后已含尾差的原币整数对照，按雇佣、门店、来源和试算修订记录复核，复核键如 `@cost:A1`。无分摊或无财务金额保留缺项。完整对照和试点一旦选用分店口径，须覆盖各雇佣全部实际受益店，两侧的分店金额各自加回个人总成本。试算明细及 CSV 保留门店编号、原表行、依据及差额。未选用分店口径的工作簿沿用原有对照范围。

来源正文可设置 `reconciliationMode=complete`。试算回读 `reconciliation` 中每侧金额和状态、依据区间、文档摘要及行号。完整对照缺项形成待核事项。既有 `differences` 继续提供可计算的差额，指标差异以 `@gross` 等作为复核键并单列 `metric`。复核备注按选定试算修订回读于 `resolutions`。

试点在当前修订详情的 `pilotReconciliationIssue` 提示尚缺的财务对照或独立复核依据。无基准和局部基准可以试算。正式送审、通过复核及确认要求实际覆盖全部有效雇佣、薪项和五类合计，保留区间、币种、来源版本、批准依据及原表行。断开获批导入引用、预检与冻结金额不一致或工作簿原件摘要变化均返回 422 `PAY_PILOT_RECONCILIATION_REQUIRED`。锁薪时复核记录缺失、分类无效或复核人不符返回 422 `PAY_PILOT_REVIEW_REQUIRED`。影子批继续只作试算，已确认历史按原修订读取。

确认时服务器重新取数、独立计算并校对冻结结果，金额、义务、成本受益店等不一致返回 409 `PAY_CALCULATION_CHANGED`，事务回滚。重发原批次动作会按当前授权和放行复查回执归属，变更请求内容沿用 409。老回执没有绑定字段时，原 POST 另核人员、批次、修订、动作及理由的唯一审计记录，GET 仍返回 404。

复核人逐项选择 `employment`（人员或雇佣）、`source`（来源）、`period`（有效期间）、`formula`（公式）、`precision`（精度）、`finance`（原财务口径）或 `operation`（操作），并填写复核说明。归因与说明一并写入实际批准修订。旧审批保留原说明，页面显示未分类，CSV 在原列末尾增加 `复核归因`，旧记录该列留空。

来源选择填入正文 `sourceSelections[]`，每项为 `groupId,candidateId,reason`。保存和独立批准重校候选范围及摘要，候选变化后须重新预览。计薪步骤的 `sources[].authority` 展示选中和备选的原版本及选择理由。确认以实际采用的源证据核对重复工时，未采用候选留作审计依据。

工作项标识由批次编号和类别组成。付款取支付期，税供款取税供款期，工资单及成本取工资期。工资单发布推进本项修订。文件排队、就绪、过期和付款指令各自保留状态。未启用的外部通道处于待办理。

整账套财务可读取四项。关账角色读取工作项元数据，分项证据依对应职责补充。资金经办与复核读取付款项及同确认修订的指令状态和 `paymentReceipt` 封存回执计数。回执审核期为 `pending` 或 `rejected`，独立批准后以 `posted:<reported_state>` 区分受理、未知、失败、部分或全额核结及退款。工资单发布角色读取工资单项。来源经办及复核可查冻结的地区核定依据。成本角色按已授权受益门店读取成本归集及工作簿。工作项权限提供已确认批次列表的入口，工资明细和文件内容仍各依现有权限读取。

发布授权按账套和确认批管理，通知的撤回和重发对单个雇佣办理。发布累计更正版停用同一原批的旧通知，包括该更正版已明确冲回的雇佣。员工可查本人旧通知状态，金额和薪项以本人仍发布的确认版为准。

本人有效工资单读取复查当期 `data`、`publication` 和 `calibration` 放行。条目保留方案版、薪项编码与冻结名称，`calculation` 按月薪、时薪、已核来源和公式说明本次计算。月薪及时薪提供各段 `start,endExclusive,rate,quantity,quantityUnit,divisor`，费率按最小货币单位，数量和分母为精确整数字符串。已核来源金额可列对应覆盖区间。取件返回计划支付期 `paymentPeriod` 和本批付款状态。状态按该张工资单发布的净额及原确认批的实际资金凭据计算，同一批的更正及退款沿原指令归属。不同常规批和独立补发单独判断。尚未发布的更正继续沿本批核对凭据，原通知的判断净额仍为已发布净额。旧账只有共享资金汇总且能证实唯一原确认批时，可按该批回读。缺该批证据或资金归属待核时，正向未证实结清的工资单可返回 `unverified`。

异议记录按原通知的 `batchId,employmentId,period,confirmationRevision` 回读，含 `assignedRole`，结案后提供 `resolution,resolvedBy,resolvedAt`。旧结案缺实际时间时保留为空。在数据放行仍有效时，员工可按已撤回或停用的原通知办理异议及查看结论。

### 薪资名册与标准依据

查询路径为 `GET /api/v1/payroll/scopes/{scope}/salary/roster?period=YYYY-MM`。本月数据须已放行且当前账号具备该账套全部门店的 `intake` 或 `approveSource`。单独的标准维护、核算、门店、成本或本人权限不能读取人员档案或本接口摘要。`summary` 非空值只接受 `1`。请求失败沿用薪酬错误响应。

- 完整响应含 `counts`、`items`、`sources`、`profiles` 和 `standards`。空数组可以省略。`sources` 只含批准计薪来源的版本元数据，剔除更正工作簿，不回传来源正文。`profiles` 包括本月雇佣的独立档案及各修订，`standards` 仅含与本月相交的批准或已替代薪资标准。两个批量查询位于同一事务，不受通用版本列表单页条数约束。
- `items` 按来源版本和雇佣逐条保留 `sourceVersionId,employmentId,personId,employeeNumber,employeeName,store,start,end`。生效区间取雇佣与工资月的交集，截止日不含。`segments` 列出当前来源对应的取薪片段，可为空。月薪和时薪为最小货币单位的整数字符串，明确的 `"0"` 与未给费率分开。`approvalRef`、合同和等级版本随有效片段回读，不采用来源自报的标准目录凭据。
- `basis=profile` 表示存在独立批准档案，`approvedId` 标识生效版。解析调用与试算相同的档案、等级、合同及工作门店核验逻辑。该档案与当前雇佣不兼容时标记冲突，不自动改用外部费率。原来源携带的费率作为 `external` 单独列出供核对。无独立批准档案时，`basis=external` 表示当前已批准来源携带能完整覆盖有效区间的核准标准。`none` 表示没有完整可用的标准。
- `status` 分为 `approved` 已定薪、`external` 已有外部核定标准、`missing` 待定薪、`pending` 定薪或调薪待审批、`conflict` 薪资标准冲突。`pending` 布尔值仅表示当前批准基准仍有待审申请，审批前仍保留原取薪依据。冲突优先展示，`issue` 用于解释需核实的差异。冲突行保留各笔证据供核查，不代表可直接计薪。月薪和时薪同时存在时不在此决定叠加或替代，继续按实际方案预检。
- `summary=1` 只返回 `counts`。`people` 为批准名册中本月有效雇佣编号的去重数，同人多份雇佣分列。`conflict` 与 `missing` 分别为标准冲突和缺少完整依据的用工数，`pending` 为待审批用工数。不同来源的相同雇佣按同日生效的费率核对，重复来源不累加。`uncertain` 包含日期非法、同号异人、冲突或不同来源覆盖与门店不一致的用工，可能与其他计数交叉。只有无歧义的有效雇佣才计入 `starters`、`leavers`、`transfers`、`raises`。前两项按入职首日落在本月、截止界点早于下月判定，后两项按月内生效片段的工作门店、费率发生变化判定。这些统计描述已批名册内的用工，不能代替已锁薪人数、正式人事调令或跨月异动结论。

### 草稿编号与名单引用

- 新建方案、来源、财务模板和首发试算，界面按类型及工资月生成一次归档编号。仅在新建空方案时建议使用该编号作为业务方案编号。可按真实业务编号调整。修订、试算、收起和失败后继续办理时保留原编号。`key` 参与当前范围内的版本归档，与命令去重的 `commandId`、业务版本及批准凭据分别处理。
- 名单候选来自同一授权账套及工资月的已批准来源，按雇佣关系关联人事行和原有效日期。排除更正工资总表。选择只填入身份与日期，门店需经办核对，薪资、凭据、文件和分摊均不继承。文件校验值通过本机计算。仅上传摘要的场景无法凭此取回原文件。
- 地区材料由经办选择并核对摘要。服务端仍按原契约复核所选区域、雇佣与期间，前端的结构检查不提供电子验签。合成规则调试通过 `rules/sandbox` 单独执行，界面限定当前已批方案和所选月份，服务端按合成范围及配置权限办理，调试结果不进入规则审批。

### 来源核对和脱敏问题清单

- 单方案预检 `POST /batches/preflight` 在 `people[].salaryBasis` 标明所选来源与工作期间对应的取薪依据。`profile` 为解析有效的独立批准档案，`external` 为覆盖工作期内有效雇佣且凭据和费率完整的已批准外部标准，已核零费率计入此类。`missing` 为标准、凭据或覆盖片段缺失，`review` 为日期、片段或已批档案匹配待核。`profileRevision` 仅表示所引用档案的版本。实际方案适用性、资格及分摊按 `profileGap,profileIssue` 和来源核查结果继续判断。
- 只有同时具备整账套 `intake` 或 `approveSource` 的预检经办才会收到 `people[].salaryConflict=true`。检查仅限当前账套、工资月、工作期内相交日期和本次雇佣，比较有效批准来源中的人员身份和已核同日费率，已批准独立档案优先于外部费率。已替代的来源、更正工作簿和无法核实的来源不作为比较依据。未发现该类冲突或没有名册读取权时省略字段，不能据此断言整月资料完整。预检不返回其他来源的档案、合同或金额。提示不计入 `issueCount`、问题清单或其 `checkDigest`，不改变方案选择、计薪和审批。
- 单方案预检和分配预演均按工资期、三份批准版及获批薪档检查。前者以 `checkDigest` 绑定本次条件和结果，后者沿用 `digest`。`issueCount` 为完整问题清单的条数，分配预演为零时可省略。`sourceChecks` 无来源检查时可省略。各行按需提供 `employmentId,itemCode,inputCode,start,end,store,unit,status,message` 和 `references[{sourceId,version,documentRow}]`。截止日不含。名单外来源保留待核提示，省略雇佣、门店和原始凭证标识。数量、工资金额和审批理由不随预检返回。
- `known` 表示已核，`zero` 为明确已核零，`not_applicable` 为不适用，`optional_missing` 为可选来源未提供。若实际执行的公式分支读取该项目，缺项按 `missing` 提示。公式依赖已舍入的前序薪项时，按与试算相同的规则选择分支，回传结果只含来源检查。`pending,missing,conflict,invalid` 表示待核、缺失、冲突或无效。普通预检仍允许建立草稿继续排查。分配预演按各雇佣最终方案核对，存在未决问题时 `ready=false`，直接提交被拒。
- 从当前预检或当前分配预演下载，对应清单包含方案、名单、档案、分配和来源的未决项。`名单序号` 对应 `people` 原始顺序，从 1 开始，名单外或整批问题为空。原表行仅使用已回核工作簿的数字行号。下载不接受姓名、原始数据行或筛选后的问题列表。前端核对工资期、批次用途、表头、文件名、字节摘要及总条数。切换作用域、撤权或批准版变化后清理失效结果。历史分配依据只读。

### 分配与分批复核

1. 预检确定公司默认方案、来源、模板及工作区间。额外规则限 1 至 200 条，含默认方案最多 32 个版本。只用默认方案的账套可直接建单批。传入非交接店、非在期雇佣或非本账套本期的已批准方案时返回 409，权限不足返回 403。
2. 个人例外优先于交接店，交接店优先于本账套的公司默认。单改底薪维护个人薪档。同一层级多次命中或目标方案不覆盖工作期、薪档不匹配均阻断整份申请。已批准人员按最终方案聚合。同一批仅采用一个方案版本。
3. 审批及建批在雇主锁内核验预演摘要。申请、批准、建批各自重试复用原命令号。建批成功后回读申请 `batches[]`，按 `batchId` 分别试算、送审、复核和确认。分配批准不会确认工资。若试图通过普通批次绕过已批准的分配或替换版本，返回 409 `PAY_ASSIGNMENT_BINDING`。已送审或已批工资须先按原批撤回，已确认工资走原批更正。撤回未结批次后，仅使用未结雇佣的获批名单重新申请。
4. 普通预检的 `people[].assignmentReserved=true` 表示已有获批分配占用。分配预演的 `people[].reservation` 显示受控原因，受影响雇佣标为 `blocked`，申请不可提交。脱敏清单区分 `ASSIGNMENT_PENDING`、`ASSIGNMENT_RESERVED` 与 `WAGE_CONFIRMED`。待审时仍可建立普通草稿。审批、建批排除原申请自身，复核其他占用与最新确认。旧摘要下载须重核，原因变化时返回 409。
5. 分配按账套、工资月、用途、工作区间及来源名单办理。影子分配与正式分配独立。薪档变化遵循试算时取最新已批档案、送审与确认时核验冻结修订的现有规则。

## 顺序与验收

```mermaid
sequenceDiagram
  participant O as 经办
  participant A as 独立复核人
  participant P as PAY
  participant F as 财务
  participant E as 员工
  O->>P: 建批和提交试算
  P->>P: 冻结工资方案、来源、模板，持久作业计算
  O->>P: 对照逐项结果并送审
  A->>P: 通过当前修订并处置逐项差异
  A->>P: 获确认权限的人员锁定
  P->>P: 同事务写确认、来源采用、账本和四类工作项
  F->>P: 按确认修订及授权范围预览 XLSX
  F->>P: 确认预览并申请生成
  F->>P: 按确认批次查找原文件并核权下载
  F->>P: 获发布权限的人员发布工资单
  E->>P: 查询本人发布版并提出异议
```

开发验收入口为 `src/scripts/test-payroll-dev.ps1`。使用独立数据库、随机会话密钥与合成账号，试算、复核和确认走真实 API。工作簿包含模板及确认版元数据、工作表保护和文本型编号。客户要求的打开口令须按签认方案另行验证，已配置的模板可选择工作表编辑保护或 Excel 文件打开密码。真实渠道默认关闭，付款工作项供核对和办理，员工到账仍依权威凭据判断。

财务模板的 `storeLayout` 可选 `fiveSheets`，留空沿用单表。生成使用确认修订已绑定的模板。五表含门店工资表、汇总表、人员清单、计薪工时和工资单，均按同一交接门店筛人员。工时页从本次已确认并属于该门店的时薪依据提取工时。

在隔离账套可独立批准固定版 `storeLayout=fiveSheetsXLSM`。门店输出沿用 `kind=store`，格式由确认修订绑定的模板确定，申请人仍按实际交接门店核权。固定工作簿内 A4 工资单使用本店雇佣编号下拉及本地公式，输出保留冻结金额、前导零和模板保护，可选服务端配置的打开口令。下载后缀为 `.xlsm`，媒体类型为 `application/vnd.ms-excel.sheet.macroEnabled.12`。现行测试格式不包含 VBA 部件，真实客户格式与留存按签认验收。

整账套财务权限可生成 `reconciliation`，员工扣项和雇主负担按确认分录分两个页签。更正批输出当次净差。工资单的员工线上交付仍由独立发布入口控制。

预览和正式工作簿使用同一确认快照、门店或雇佣筛选及单元格校验。预览的行数包含标题、元数据、表头和合计行，明细条数对应当前类型的授权记录。门店工资表使用交接店，成本使用受益店。预览只返回汇总数据和所选范围。要求打开密码的模板缺少服务端配置时，预览返回 422。生成和取件继续复查当前授权。

同一导出命令重放保持任务和文件标识，并按当前授权和有效期回读。生成前与文件提交前，工作器重验发起会话、实际人员、确认版、模板和当期授权。中断任务可在租约到期后接管，最多三次领取，旧租约无权提交。会话失效、撤权、放行不可用和生成失败保留受控原因。

文件到期时间从生成成功起算。当前有权的用户可以查询已过期状态，内容下载返回 404。旧文件沿用原摘要和链接，生成时间关联同事务审计。

财务和门店经办重新进入已确认批次后，可从历史查找获权的原文件。作业与同编号文件合为一个条目，原确认修订及模板换版前的元数据继续保存。使用该账套和批次返回的游标续页，每次重新核权。状态及真实取件继续复查授权和放行，撤权后的记录从列表移除。

## 区域、财务更正、成本和内部资金

| 方法与路径 | 主要字段 | 返回及权限 |
| --- | --- | --- |
| GET `/regional?period=2027-07&view=ledger` | 可选 `kind` 为 `cn`、`hkPay` 或 `hk`。需整账套 `intake` 或 `approveSource` 和当月数据放行 | 返回当月各状态的全部修订，在摘要上增加 `ledger`。每个缴费项目只有一个已核基数，个人和单位分别记录应缴、实缴及差额。省略 `view` 只返回原摘要 |
| GET/POST `/regional` | GET `period,kind`。POST `commandId,period,kind,cn/hk/hkPay`。`cn` 或 `hkPay` 还须填顶层 `rosterVersion` | 核定事实生成待复核提案。入薪核定须选择同账套同工资月、覆盖核定区间的已批名单。结果保留 `employmentBinding` 的原名单版本及摘要。列表复查现行角色和工资月数据放行 |
| GET `/regional/{id}`、POST `/regional/{id}/review` | GET 可选 `period`。复核填写 `expectedRevision,decision,reason` | 详情复查实际工资月的数据放行。保留输入结果摘要。独立批准后仅 CN/HKPay 可作为 `regionIds` 加入同周期来源，审批新版本会使受影响的旧引用失效 |
| POST `/regional/{id}/workbook` | `commandId,expectedRevision`，针对已批准的香港雇主申报修订 | 来源经办按已核字段生成内部复核 XLSX。实际下载字节、底稿摘要和区域结果摘要封存，每个区域修订保留一个工作簿 |
| GET `/regional/{id}/workbook/status`、GET `/regional/{id}/workbook` | 可选 `period`，依据区域记录编号 | 经办或来源复核员回读事件、表式与模板版本、批准截止日、底稿版本、前版摘要、归档标志和通道状态。就绪后下载封存文件，响应附 `X-File-SHA256`。待复核与未通过版本禁止生成或取件 |
| GET `/annual-tax-references/candidates`、GET `/annual-tax-references` | `period` 为年度申报事件所在的工资月，`limit` 默认为 100，最大 100，续查传 `cursor` | 发放角色回读当前批准的年度底稿、可选字段，以及已发放、撤回或替代的员工参考版本。两表各返回 `items` 与可选 `nextCursor`。游标不能跨接口、用户、账套、期间或授权范围复用。拒绝失效游标返回 400，撤权返回 403 |
| POST `/annual-tax-references` | `commandId,regionalId,expectedRegionalRevision,basisBatchId,expectedBasisRevision,fieldNames,reason` | 以同账套确认版核对实际雇佣与自然人。发放记录和 XLSX 冻结选定的批准字段。同一发放重试回读原文件 |
| POST `/annual-tax-references/{id}/withdraw` | `commandId,expectedRevision,reason` | 已获权发放人撤回指定版本，对应员工链接失效 |
| GET `/my-annual-tax-references`、GET `/my-annual-tax-references/{id}/file` | 可选 `period`。文件通过发放编号获取 | 员工当前会话及账套权限与冻结自然人一致，且年度底稿仍生效、参考仍已发放时，才能读出获准字段和封存 XLSX |
| POST `/batches/{id}/adjustments` | 原确认 `expectedRevision`，`sourceKey`、可选 `planKey,templateKey` 和依据 | 同一原批、实际对照确认与签认依据回读既有更正。试算冻结实际采用的对照批次和修订 |
| GET/POST `/batches/{id}/adjustment-workbooks` | 原批编号。签发填 `commandId,expectedRevision,storeId?`，`expectedRevision` 为原批确认修订 | 经办签发 XLSX，冻结当时实际累计确认的批次和修订、已核来源、公司或所选交接门店及可改薪项。GET 回读签发历史 |
| GET `/adjustment-workbooks/{id}`、GET `/adjustment-workbooks/{id}/file` | 签发编号 | 回读父版、来源版本、冻结快照摘要、签发文件摘要和行数。文件按当前账套、职责和期间放行下载 |
| POST `/adjustment-workbook-imports`、GET `/adjustment-workbook-imports/{id}` | 上传 `?issueId=...`、`X-Command-Id` 与 XLSX 二进制。详情回读重传文件、候选来源摘要、逐项前后及差额和公司、员工、交接门店及成本受益店的分拆 | 比对签发标记、完整行与锁定列后，用冻结来源试算。空白为保留，数字零为明确归零。同一文件重传回读原修订，对照版已前移时新文件返回 409。无变更或计薪差异不能采用的预检保留 `blocked` 及问题 |
| GET `/adjustment-workbook-imports`、GET `/adjustment-workbook-imports/{id}/original` | 列表按 `period` 查询，可加 `rootId`；原件按预检编号下载 | 经办或来源复核员按授权回读与复核。下载封存的原始 XLSX 并回传文件摘要，历史版本保留 |
| POST `/adjustment-workbook-imports/{id}/review`、POST `/adjustment-workbook-imports/{id}/adjustment` | 来源复核使用 `commandId,expectedRevision,decision,reason`；建更正使用 `commandId,expectedRevision,reason` | 独立来源复核通过后生成绑定的来源版。有权经办以回传修订建唯一更正批，按试算、送审、审批和确认办理。旧来源版与旧资金凭据保留 |
| POST `/rules/validate-plan` | `period,plan`，可选方案 `key` | 配置或规则复核角色在当期数据放行后检查草稿。返回 `valid,issues,orderedItemCodes,requiresTrial`。问题含 `code,field,message` 及适用的 `itemCode`。按实算编译器给出执行顺序，按当前生效版判断是否需要受控试算 |
| GET `/rules/item-catalog?period=2026-12&view=regional-inputs` | 需整账套 `configure` 和当月数据放行。只选当期已批准且可引用的 `cn`、`hkPay` 核定 | `items` 按 `inputCode` 去重排序。每项含 `inputCode,kind,catalogCode`，可选 `name,pairedInputCode,notApplicable`。无可用项目时返回空数组。无员工、人数、金额、费率及核定原件 |
| GET `/rules/item-catalog?period=2026-12` | 当前工资月 | 配置及规则复核角色在当期数据放行后读取目录。每条含 `code,region,name,item` 及适用的 `inputUnit`，区域为 `common`、`cn`、`hk`。使用预置时编辑并提交完整工资方案 |
| POST `/rules/sandbox` | `plan,cases[]`，每个用例含工资期、有效日和合成来源，可填写逐人总额与逐项预期 | 配置权限下在合成账套临时试算。普通沙箱拒绝 `regionalExamples` 和手填受保护来源。薪项调试回读引用值、来源版本、各步精确结果与量纲 |
| GET `/rules/capabilities` | 当前账套 | 配置或方案复核角色可查看手工办理、AI 配置和外部触发授权状态。`regionalExamples: true` 表示受控预演支持地区示例金额。该标记不授予配置或核定台账权限 |
| POST `/rules/trials` | `commandId,key,period,baseVersionId,reason,allowedItemCodes,cases`。首次发布省略 `baseVersionId`。填写 `plan` 或历史 `restoreVersionId`。案例可选 `regionalExamples` | 需整账套 `configure` 和当期数据、政策放行。保存允许影响的薪项、案例、逐项预期和结果。范围超出、预期不符或应验证的项目缺少有效案例时返回带依据的 `blocked` 回执 |
| GET `/rules/trials`、GET `/rules/trials/{id}` | 历史列表按 `period` 查询，可选 `key`（兼容 `objectKey`，两者同时填写须一致）、`limit`（默认 50，范围 1 至 100）和 `cursor`。响应包含 `items,pageSize`，有后续时返回 `nextCursor`。续页需保持账号、授权、账套、工资月和方案键一致。详情按试算记录编号查询 | 需整账套 `configure` 或 `approvePlan`。列表只返回摘要。详情核对当期放行及证据摘要后，回读方案、原案例（含已提交的 `regionalExamples`）、逐项差异、影响范围和提案状态，按原规则补充公式各步量纲 |
| POST `/rules/trials/{id}/propose`、POST `/versions/{id}/review?kind=plan` | `commandId` 生成与试算证据绑定的提案；复核使用 `commandId,decision,reason` | 仅原经办可按通过的证据生成提案，复核另用自然人账号。基线变更或试算依据失效返回 409。回退从封存历史规则取方案，在当前基线上试算并批准后形成新版本 |
| POST `/versions/{id}/restore-rule` | 退役方案版本、`commandId,reason` | 适用无计薪变更的兼容回退；涉及薪项、公式或通用计薪参数变更时使用 `/rules/trials` |
| GET `/costs` | `period,view,storeId,brandId,costCenterId`，店别筛选与当前授权交集 | 按历史归属或管理重述列出受益店及已签认的品牌、成本中心。缺少应计依据时返回 `accrualState`，未核分母和待对账金额显示未知。返回基于实际可见筛选、金额和获批依据版本的 `snapshotDigest` |
| GET `/costs/detail` | 同成本筛选，`storeId` 必填，可选 `cursor`、`limit`（1–100） | 仅回读所选门店的工资确认、已批非工资成本、管理调整的一侧、店级对账与运营版本。分页使用相同快照，当前依据变化后继续读取旧游标返回 409 |
| GET `/costs/comparison`、GET `/api/v1/payroll/cost-groups/{group}/comparison` | 同所选账套或集团的 `period,storeId,brandId,costCenterId`，集团可选 `employerId` | 同一读事务返回历史归属和管理重述，按币种、账套、受益门店配对。两侧有确认应计依据时返回 `accruedDelta`，计算管理应计减历史应计。缺记录或缺依据以 `null` 表示 |
| GET/POST `/cost-versions`、POST `/cost-versions/{id}/review` | `nonwage`、`position`、`operations`、`restatement`，授权审批区分经办和复核 | 列表省略 `limit` 时读取当月完整授权记录，显式限制在授权筛选后生效。转出和转入须均有权限。包价与子件义务防重、预算与实账分开，合计守恒 |
| GET `/cost-kpi-bases?period=2026-12&view=historical` | 经营经办和复核的工作区，视图可选 `historical` 或 `management` | 返回有权覆盖的现行门店运营版本和覆盖依据历史。依据按活动来源标示 `current`，复核角色也可在工作区独立办理 |
| POST `/cost-kpi-bases` | `commandId,period,view,anchorStoreId,expectedRevision,evidenceRef,evidenceSha256,reason`。至少两项 `stores[]`，每项填 `scopeId,storeId,operationsId` | 绑定同集团同币种、门店及已批准运营版。至少提供一项非负整数的 `headcount,fteMilli,attendanceMinutes,revenue`，字符串传输。省略表示待核。集团去重人数取获批运营依据 |
| POST `/cost-kpi-bases/{id}/review` | 通过原办理账套和门店，以 `commandId,anchorStoreId,expectedRevision,decision,reason` 批准或退回 | 整组成员分别校验当前复核授权与期间放行。独立自然人批准重核各门店运营版本。已变更的旧口径保留历史，现行汇总按当前版本匹配 |
| POST `/cost-exports` | `period,view,templateKey`、可选门店/品牌/中心及 `expectedSnapshotDigest` | 预览后使用 `snapshotDigest` 申请导出。依据、覆盖或筛选变化返回 409。已接受作业冻结结果、模板、摘要和实际覆盖门店 |
| POST `/group-cost-exports` | `commandId,period,view,templateKey,expectedSnapshotDigest`，可加 `employerId,brandId,costCenterId,storeId`。摘要取自集团驾驶舱同一筛选的 `snapshotDigest` | 复核当前结果与摘要，变化时返回 409。各覆盖账套需有同键、同保护要求的已批模板及财务放行。冻结可见账套、门店、原币、模板版本及 KPI 结果，再进入期间成本队列 |
| GET `/cost-exports/{id}/status`、GET `/cost-exports/{id}` | 按原申请账套访问。集团文件按 `coveredStores` 的账套、发薪主体、币种和门店全覆盖核权 | 状态回读范围、模板及摘要，集团版另外返回 `groupId,groupFilter`。文件就绪后支持实际下载及校验，部分撤权拦截状态、取件及同命令回读 |
| GET `/cost-export-history` | 按原申请账套查询，`period` 必填，`view` 默认 `historical`，`layer` 默认 `scope`，可选 `cursor,limit` | 返回 `items` 和可选 `nextCursor`。按当前完整授权回读作业或原文件状态及冻结筛选。同编号作业和文件合为一条记录，下载通过现有取件入口 |
| GET/POST `/payment-intents`、GET `/payment-intents/{id}` | 合成账套、确认修订、实际雇佣、原币、正金额、收款证据版和文件摘要 | 系统办理内部准备及回执登记。模拟模式禁外部付款 |
| GET `/payment-intents/{id}/receipt-template?period=YYYY-MM` | 整账套 `funding`、合成账套、原工资月同币种 `manualFile`，仍有在途占款或已到账可核退款。每次复查授权 | 返回只读下载 XLSX 与 `X-File-SHA256`。原资金回执模板第 2 行仅以文本带入 `employmentId`、`obligationId`、`instructionId`、`currency`。其余七列由经办依凭据填写，原表预检、封存和独立审批仍必需。模板不更新台账，关账不阻断原指令核验 |
| POST `/payment-intents/{id}/transition` | `action,expectedRevision,reason` 及对应原指令凭据。批准、交接分别授权 | 占款、未知、部分及全额、获证失败、作废、退款独立状态。跨通道共享可用额度 |
| GET/POST `/payment-receipts`、GET `/payment-receipts/{id}` | 列表按 `period` 查询。提报填 `commandId,importId,rowNumber,expectedIntentRevision,reason`。回执预检原件上的 `obligationId` 取自原付款指令详情 | 合成账套里的财务经办员从无问题的封存 XLSX 选择原表行。匹配原付款指令、雇佣、资金义务、工资期和币种。经办与复核可查看冻结行、原文件摘要和提案状态 |
| POST `/payment-receipts/{id}/review` | `commandId,expectedRevision,decision,reason` | 独立资金复核以原件、原行及当前原指令版本核对。`accepted` 只登记受理证据，`unknown` 保留占用。成功、部分、失败、退款以已批准的行作为依据，复用同一资金账及回执防重 |
| GET `/payee-versions` | 账套内收款版本，支持 `employmentId,channel,limit,offset`；加 `period` 时需指定雇佣和渠道，返回该支付期适用的获批版 | 资金经办与资金复核可回读受权记录，原始收款资料按对应证据权限保管 |
| POST `/payee-versions`、POST `/payee-versions/{id}/review` | 经办登记 `employmentId,channel,effectiveFrom,effectiveUntil,evidenceRef,evidenceSha256,reason`。复核传 `expectedRevision,decision,reason` | 绑定已有确认依据的实际雇佣和账套原币。经办与复核为不同自然人。有效截止月为排他边界，相同起始月以较高的获批版本为准 |
| GET `/payee-versions/payment-basis` | `batchId,employmentId,channel` | 回读当前确认修订、工资期、计划支付期、币种及该期获批收款版本，无适用版本时返回空依据。另回读所选确认批的 `rootBalance`，含 `confirmedNet,settled,occupied,available` 最小货币单位字符串及待归属历史资金标志 `unallocated` |
| GET `/imports/{id}/original` | 预检作用域及当前权限 | 从封存回读原件，校验 SHA-256，记录受权取件审计 |
| GET `/closures/impact?period=2026-12&kind=wages` | `wages,tax,contributions,finance`，可附 `subjectId` | 下载关账状态、批次、相关任务及依据修订 CSV，按职责校验并审计取件。工资和财务以工资期为准，税供款批次按计划税供款期归组，地区核定按其实际核定期纳入。对象版附对象类型、编号、期间状态和期间修订 |

上传预检可选 `rosterVersion` 锚定同账套、同周期已批准名单；挂接草稿时来源与名单再次核验。开口令 XLSX 使用模板 `passwordRef`，服务端从 `APP_PAY_FILE_PASSWORD_<引用>` 取密，不经请求体或浏览器交接。缺凭据时生成失败。已验证合成文件需要正确口令才能解开、打开后金额和职工号与确认快照一致。正式财务文件的模板、口令交接及适用客户范围以客户签认为准。

工资项目公式沿用 `expression` 树，`op` 为小写，子项在 `args` 中。常量整数用字符串，金额和费率仍以分声明。编辑器、方案检查、受控预演和锁薪复算共用同一套规则。所有分支均核对单位、依赖和循环引用，计算轨迹只记录实际取值。表达式最多 256 个节点，根深度为 0，最深 24。

| 运算 | 使用范围 |
| --- | --- |
| `if`、`and`、`or`、`not` | 条件通过 `eq/ne/lt/lte/gt/gte` 或布尔运算产生。条件选择的两支同单位，逻辑与、或为 2 至 20 个条件。选择、与、或遇到结果已确定时停止求值 |
| `min/max/greatest/least`、`coalesce` | 同单位的 1 至 20 个候选。仅 `coalesce` 可用带单位的 `null` 作为直接候选。明确零保留，实际读取未核来源仍然报错 |
| `round/ceil/floor` | 金额、费率先按 100 分折为 1 元，其余按自身单位。`round` 默认两位，第二项为 0 至 8 的整数比例，半值远离零。取整、舍入后转回原单位。项目最终舍入独立 |
| `abs/max0/min0/mod` | 绝对值、与零取大或取小、同单位求余。余数符号随被除数 |
| `sqrt/power` | 比例开平方只收精确有理数结果，比例幂的整数指数限 −16 至 16，零底数要求正指数。扩展算式分子和分母各限 4096 位二进制数 |
| `prorata` | 金额或费率乘实际量除以应计量。两种数量单位相同，分母不能为零 |

来源工时沿用 `minute`，也可声明 `second` 保留原始精度。时薪按声明单位换算，多来源公式通过 `convert_time` 显式统一单位后再合计。各输入行保留原文件摘要及已核来源版本。

首次含公式的方案和已批准方案的计薪变更通过受控试算提案发布。标准方案初始录入与仅标识或凭据编号变更沿用独立版本复核。试点试算和证据回读按工资期校验数据及政策放行，保存和审阅的用例须使用获准的试算资料。试算提交按证据摘要防重，提案按试算编号防重。已确认批次继续引用原有冻结版本。

付款回执工作簿使用直接手工文件的原指令。工作簿中部分到账金额为本次增量，须小于剩余占款；全额到账金额须等于剩余占款。退款为本次增量，受原指令已结未退的金额限制。现有资金复核人可实际下载原表并校验摘要。结果未知和仅受理均保留未结占款，正式渠道的回执语义及来源另按客户授权验收。

香港雇主申报复核表依批准模板的字段顺序记录来源、类型和值，区分明确零和未提供。签认后的内部底稿与通道授权使用独立状态，通道当前回读为 `pendingAuthorization`。历史底稿按原区域修订取件，工作簿与工资扣项使用各自的业务依据。

香港给薪和 MPF 各有独立的核定修订，可同时加入同雇佣的来源。应给薪、员工应缴和雇主应缴进入各自工资科目。已缴及差额保留在区域依据，员工实际收款按资金凭据核对。派生输入标识按已核规则代码小写生成，分别为 `hk-statutory-{code}`、`hk-mpf-{code}-employee` 和 `hk-mpf-{code}-employer`。法定雇主供款计入人力成本。

香港法定给薪按独立核定的事件日进入覆盖该日且实际雇佣有效的工资批。漏绑已核给薪时，试算保留逐雇佣及薪项的 `REGIONAL_HK_WAGE_SOURCE_MISSING`，受影响合计与成本留待核，送审返回 422。法定给薪明确为零仍需依据，明确不适用可继续办理。试算后批准了适用依据或变更已采用依据时，旧修订的送审、审批及锁薪返回 409，漏绑变化使用 `PAY_HKPAY_SOURCE_CHANGED`。独立补发可沿用其他已确认批次采用同一核定修订及应给薪义务的证明。更正原批应引用该事件的现行批准版本。

内地核定按已批准的地区、身份、供款科目及有效期间计算。供款通过 `cn-{code}-employee` 和 `cn-{code}-employer` 进入两侧工资科目，个税通过 `cn-tax` 作为员工扣项。只有一侧的实缴金额和回执已核时，区域结果返回 `partial`，保存该侧已缴及差额，另一侧留待核验。供款和扣缴情形各自保留依据及凭据。

同雇主、币种及实际雇佣的已核内地义务与工作区间交叠时，试算核对适用区域引用。遗漏返回逐雇佣的 `REGIONAL_CN_SOURCE_MISSING`，受影响合计及成本留待核。旧修订在适用依据变化后继续批准或锁薪返回 `409 PAY_CN_SOURCE_CHANGED`。另一批已确认的全部适用义务可作为独立补发的冻结依据。

同一雇佣的相邻月存在已锁薪采用的内地个税依据，且地区、身份和累计起点一致时，审批及入薪复核上月累计收入、扣除和普通已扣。普通已扣按实际确认的区域依据核对。单列奖金税和机构实缴各自保存。前序不一致返回 `409 PAY_CN_CUMULATIVE_CHANGED`，缺同一累计上下文的已确认前序时按已签认输入审批。

内地与香港的入薪核定可先批准基础名单，再进行区域提报和独立复核。待批核定的名单版本被替换后须基于现行名单重提。已批准的核定可引用至同人的新来源，工资工号换号时仍核对原自然人绑定。名单缺失或旧核定缺可验证身份依据时返回 `422 PAY_REGIONAL_ROSTER_REQUIRED`。名单失效、覆盖不匹配或换人时返回 `409 PAY_REGIONAL_EMPLOYMENT_CHANGED`。已确认历史按原文件回读。旧版核定如需再次入薪，核对同一自然人及原确认的逐项采用记录。

已核适用的 MPF 需要与同雇主、原币、雇佣及实际工作区间核对来源。漏绑时试算保留 `REGIONAL_MPF_SOURCE_MISSING`，受影响雇佣的合计和成本留待复核，送审返回 422。试算后新增的适用依据仍需重新试算和复核，旧修订的送审、审批或锁薪返回 `409 PAY_MPF_SOURCE_CHANGED`。已核零同样需要依据，明确不适用的范围可继续办理。

独立补发可使用已经确认的同一供款义务，以原确认批的两侧稳定义务证明完整采用。新试算只保留该采用证明的摘要。此后补齐的采用依据需要重新试算，旧批准修订不能直接锁薪。

员工年度税参考通过本人入口发放。发放以当前已批准的年度底稿和已确认的实际雇佣为依据，文件只呈现经办明确选择的批准字段。底稿被更正后，员工入口停用旧参考链接，待发放人按新底稿确认。年月过滤按申报事件的工资月，观察期间按该底稿签认值显示。

调整表填写已核直接金额来源的新累计最小货币单位数值。现行组合、计量政策及未选行随已确认版锁定，依赖项目通过计薪规则一并核差。工资按交接店归组，成本按受益店分摊。试算与来源复核保留原确认及实付，更正确认按原义务登记计薪净差。正式财务模板沿用客户签认口径。

集团授权成本通过 `GET /api/v1/payroll/cost-groups/{group}/summary`。条件为 `period,view` 和可选 `employerId,brandId,costCenterId,storeId`。分币种返回集团、发薪主体、工资组和门店的获权成本。汇总指标包括人数、FTE、出勤小时、营收、人均成本和营收比。单店沿用该店获批运营版，多店要求与当前视图下的可见门店及运营版本完全匹配。来源编号和修订在 `kpiSource` 内返回。零人数或零营收保留零，相关比值显示待核。

**PAY-23、PAY-24 应计依据。** 单账套 `/costs` 的 `stores[]`、集团汇总的门店行和各层 `totals`、两种 `/comparison` 的 `historical` 与 `management` 均按下表读取。先判断 `restricted`，再读可选字段 `accrualState`。每个币种和层级按本次筛选后可见的账套及门店分别判断。

| 业务情形 | `accrualState` | `accrued` | `costPerHeadMinor`、`costToRevenueBps` |
| --- | --- | --- | --- |
| 有归集依据且允许披露 | 省略 | 原币最小单位整数字符串，已核零为 `"0"` | 各自分母已核且大于零时计算，否则为 `null` |
| 门店缺少依据，或分组内所有门店均缺少依据 | `"missing"` | `null` | 均为 `null` |
| 分组内仅部分门店有依据 | `"partial"` | `null` | 均为 `null` |
| 本店或分组内任一门店受限，`restricted: true` | 省略 | `null` | 均为 `null` |

缺少应计依据时仍保留已核的组成金额、预算和经营数据。客户端不得把各项相加填补总额，也不得用部分门店的应计除以全部门店的人数或营收。比较时，某一口径没有该门店记录则该侧为 `null`，有记录但缺应计依据则保留该侧对象并标为 `"missing"`。仅两侧应计均可读时返回差额，其他情况 `accruedDelta` 为 `null`。

**成本报表与分摊明细分权。** `cost` 按受益门店控制汇总和口径对照的可见范围。期间和集团文件同时检查每家店的金额披露条件。`GET /costs/detail` 与批次导出 `kind=cost` 都要求 `cost` 和 `costDetail` 同时覆盖目标门店。空门店整批文件要求两项均为整账套。同集团不同工资组的同名门店不可互相借权。

| `cost` 范围 | `costDetail` 范围 | 可见汇总行 | 可查门店依据或批次成本分摊文件 |
| --- | --- | --- | --- |
| A1 | 无或 A2 | A1 | 无 |
| 整账套 | A1 | 全部受益店 | 仅 A1 |
| A1 | 整账套 | A1 | 仅 A1 |
| 整账套 | 整账套 | 全部受益店 | 每店及整批 |

汇总行可见时，仍须判断工资金额能否披露。单批增量或整月净额中，只有一位自然人贡献某个受益店分摊组合，或无法可靠核对归属时，相关门店的金额要求同店 `costDetail`。非零管理重述关联的门店在管理口径下沿用这一要求。筛选门店、品牌或成本中心不会解除限制。

缺少该权限时，响应带 `restricted: true`。`payrollAccrued`、`managementAdjustment`、`accrued`、`paid`、`posted`、`pending`、`costPerHeadMinor`、`costToRevenueBps` 均为 `null`。包含受限门店的上级合计也隐藏这些列，任一侧受限则 `accruedDelta` 为 `null`。界面区分受限、待核和已核零。预算、非工资项及独立经营指标仍可查看。受限范围不能申请期间和集团报表，返回 403。仅选择可读金额的门店后可重新申请。对已受理的作业和文件，按申请时冻结的明细要求及当前授权复核。

仅汇总者不能据此读取批次、任务或批次文件历史。其他职责独立授权，财务或关账可查看任务状态，未获明细权时不返回成本归集及工作簿证据。无权的详情、预览、生成、命令重放、状态及下载返回 403。历史按当前范围过滤后分页。执行时失权的请求标为 `blocked / permission_revoked`，未产生文件。收到权限拒绝时前端重新查询账套并清除失权内容。

门店成本明细的 `entries` 按工资确认批及修订、非工资科目及批准版本、或管理调整版本回读应计依据。管理口径只展示所选门店的有符号调整额。真实支付、预算及入账取 `position` 的已批店级版本，对账分为 `known`、`needs_basis`、`basis_changed`、`not_applicable`。币值以最小货币单位表示，未知为 `null`，已核零为 `"0"`。运营数据来自当前门店版本。

单账套和集团导出摘要同时绑定获权的事实与实际批准版本。同金额重新批准可见依据后须重新查询，已接受的作业按原快照和当前权限取件。

新申请的期间成本工作簿将缺少依据的门店“实际应计”和含该店的应计合计标为“待核”。集团工作簿在对应门店及受影响的工资组、法人、原币合计行，将应计、人均成本和成本营收比标为“待核”。其他已核门店、独立币种和已核经营数据照常显示，已核零元仍为数值 `0.00`。补齐依据后需重新查询并申请新文件，重新下载只返回获权的原文件。

正式账套的财务文件需要该工资月的有效放行，以及与实际冻结的模板 ID 和内容摘要一致的签认。预览、申请、后台任务、状态及取件核对此条件。集团工作簿同时核对办理账套及其覆盖成员各自的签认。签认缺失、失效或摘要不匹配返回 `422 PAY_FINANCE_TEMPLATE_SIGNOFF_REQUIRED`，历史列表只显示当前签认可读的文件。旧模板获准后仍可按原版取件，新版需要独立签认。

财务可从所选申请账套的历史找回原月和原口径的成本文件。列表按当前授权过滤后分页，并回读冻结的覆盖、筛选、模板和摘要。旧版直接生成的文件同样可回读。过期记录提供文件状态，原件下载返回 404。

集团成本工作簿每种原币一个页签，含集团、法人、工资组及受益门店的成本合计、指标与其来源修订。工作簿保留当次筛选、快照摘要和模板版。文件保留期限按办理账套及所有覆盖成员的获批模板取最短时限。排队后运营或成本来源更新，由下一次申请采用新快照。既有文件在到期前按原快照及现有授权回读。

方案薪项可填写 `label`、`catalogCode`、`taxTags` 和 `disabled`。省略 `disabled` 时启用。目录的 `cn-tax` 是业务固定来源，其他地区预置按所选已核规则绑定声明的输入。停用需要选填的非基础项目及覆盖雇佣的已批准不适用事实，已有版本的停用须提供明确的 `notApplicable` 用例预期。若事实明确适用，试算返回 `DISABLED_ITEM_ELIGIBLE`。重新启用通过获批准的适用事实及明确的候选薪项金额进行逐项试算。旧试算推进前重核冻结的法定义务及前次确认依据。

负差待核从 `GET /batches/{id}/funding-followups` 回读，附可归属到同工资组的当前资金余额。`POST /batches/{id}/funding-followups/resolve` 需资金复核授权及原因，用于登记复核结论。实付和退款仍沿原付款指令及其银行或代发凭据办理。

逐项匹配按所选确认时的正额应发项目核对。列表上的 `itemName` 来源于对应冻结版，不接受客户端填报非空名称。已入账另付与已入账支付期初的净实付均占用同一工资义务，期初退款只减一次。登记、匹配及批准分别复核对应工资组权限。预登记需已放行数据和核对口径。来源或归属冲突时，禁止据此入账或重放给其他员工。退回不写资金。

历史另付款处于待匹配或待复核时，暂缓同一雇主、雇佣、期间和币种的新付款准备、审批及交接。原付款指令继续按权威凭据核对。认领的已另付款按原归档确认修订的累计净额核对该批剩余额度。占款未解除、雇主共享余额不足或原确认批额度不足时，凭据保持待核并返回 422。复核入账只更新资金账。原确认工资、工资义务和成本沿原业务记录回读。已使用的历史凭据或内部指令回执不得再作为另付款依据。

支付期初表每行对应一笔原付款指令，填写 `employmentId`、`obligationId`、`instructionId`、`settled`、`occupied`、`currency`、`asOf`、`sourceId`、`version`、`approvalRef`。金额填最小货币单位的整数，双零也要明确填写。`asOf` 采用 ISO 日期，最晚为工资期首日。金额合计为所有行已结与占款之和。每行须关联同雇佣、同周期和同币种的已确认工资正项。期初只能在形成既有资金历史前送审并入账。待复核及原占款未清除期间暂缓新付款。结算和退款沿原账套的已登记指令推进，同雇主新增其他工资组义务后仍可按原凭据核结。明细保留已结毛额及退款，资金余额按已结净额计算。

同一雇佣在同一雇主、工资期和币种有多组资金依据时，已授权工资组的确认批仍可查询和办理。共享余额和付款依据各自复核所有参与工资组的整组财务权限。新准备及交接要求资金经办，独立审批要求资金复核，按该动作重核所有参与组，命令重放遵循同一认证和授权。已另付款登记和批准分别沿相同权限。权限不全返回 `403 PAY_FUNDING_SCOPE_REQUIRED`，响应省略各组标识、金额及数量。本账套无原确认义务时返回 404。

人工准备、独立批准和交接在同一资金义务锁内重核所选确认批及雇主共享余额。原批和相关更正确认共用该批额度，独立补发使用自己的确认批。选定批额度不足时返回 `422 PAY_PAYMENT_ROOT_BALANCE`。旧记录缺乏确认批归属时，保守从新付款可用额度预留，实际已付和占款仍按已知凭据分别展示。已经交接的原付款继续按原账套与指令读取和核对，具备同雇主其他工资组权限也不能跨组办理原指令。

收款资料按批次的计划支付期选择最近适用的获批版本，所选版本到期时该期收款保持待核。换版后按旧资料准备或交接的指令受阻。若已有付款占用，需对原指令取得未移交、实际到账、失败或退款等凭据后办理相应动作。历史在途指令继续按旧业务键核对，既有命令按原权限和参数回读。

关账清单区分关账版本、非影子批次、工作项、地区核定、工资异议和财务凭据。工资异议、付款指令、另付凭据及占款按状态汇总。表内列出工资、支付和计划税供款三个期间，省略个人标识、工资金额、账号、付款流水及自由文本理由。工资关账阻止新常规批确认，原义务更正保留独立审批。财务关账校验新付款准备、批准、交接和历史另付款入账，原指令在途回执仍沿原资金流程核对。

期间和对象独立版本化，任何一层关闭均约束相应普通操作。对象版财务清单仅返回选定雇佣的资金凭据摘要，业务编号用于定位该凭据。回执行可按内部提案编号和修订查找，并列出原工资确认修订及三个业务期间。财务期间清单按原确认批次和回执状态汇总数量。准确匹配到封存回执的原指令事件通过 `receiptEvidenceId` 打开受权的提案详情。地区对象版限于指定核定根在当期的修订。

更正详情的 `adjustment.parentId` 指原始锁薪批次，`adjustment.baseline` 指试算实际对照的确认批次、修订和时刻。复核者可看累计前后及按稳定义务和受益门店的净差。当前确认变化后，`baselineStale` 标明旧基线，送审、批准和确认返回 409，已授权的退回与撤回仍可用。请从原批次按当前确认重新发起更正。已经确认的历史批次仍保留当时的前后对照。

期间成本报表的历史承担和管理重述各使用申请时已核定的聚合结果。新增授权或获批重述仅影响后续申请。当报表范围部分撤权，原任务停止生成，按新的有效范围提交新请求。任务结束后保留原摘要、筛选、门店集合和状态，清除渲染所用的临时快照。

## 社保与薪税的台账及方案选项

`GET /regional` 的 `kind` 筛选核定种类。台账中的 `ledger.categories` 标明实际业务，同一笔内地核定可同时包含 `contribution` 和 `tax`。`ledger` 提供 `employmentId,region,periodStart,periodEnd,currency`。有原名单绑定且核验通过时返回 `rosterVersion` 以及已登记的 `employeeName,employeeNumber`。香港雇主申报和无绑定的历史核定不借用现行名单。台账不返回提案正文、规则费率和审批凭据。

| 核定种类 | 台账的业务类别与结果 | 工资方案可引用的输入及性质 |
| --- | --- | --- |
| `cn` | `contribution` 的 `contributions[]` 记录社保、公积金等已核缴费 | `cn-{code}-employee` 个人扣减，`cn-{code}-employer` 单位负担 |
| `cn` | `tax` 的 `withholdNow` 为本期应扣个税 | `cn-tax` 个人扣减 |
| `hkPay` | `wage` 的 `wageState,payable` 为给薪状态和金额 | `hk-statutory-{code}` 应发 |
| `hkPay` | `mpf` 的 `contributions[]` 记录强积金，资格已核时可见 `employeeStatus,employerStatus` | `hk-mpf-{code}-employee` 个人扣减，`hk-mpf-{code}-employer` 单位负担 |
| `hk` | `filing` 的 `eventKind` 可为入职、离职或年度申报 | 无工资输入 |

每行缴费含 `code,state`。已核计费基数为 `base`，个人和单位各自的应缴、实缴及差额分别用 `employeeDue,employeePaid,employeeGap` 和 `employerDue,employerPaid,employerGap` 表示，对账状态见 `reconciliation`。金额均按最小货币单位传整数字符串。未核金额省略，`"0"` 表示已核为零。查阅历史修订需同时看外层审批状态。

`GET /rules/item-catalog` 省略 `view` 时返回九项可编辑模板。指定 `view=regional-inputs` 时只列本月可用参数。`{code}` 取已核规则编码的小写，`catalogCode` 指向模板。`name` 优先采用当月同币种有效已批方案中的一致项目名称。个税、强积金和法定给薪可回退至预置名称。未明确命名的内地缴费项目不按编码推断险种。

缴费两侧通过 `pairedInputCode` 相互指向。方案用 `inputs[inputCode]="minor"` 声明单位，工资项目用 `method="source"` 直接引用，并按 `kind` 区分 `deduction`、`employer` 或 `earning`。当月该参数的核定全部明确不适用时返回 `notApplicable: true`。任一雇佣存在已核金额（含零）时省略标记。已选核定包含的不适用项仍需登记单位和项目，预检逐条核验来源，不适用项不生成金额分录。

## PAY-25 受控预演案例

1. `POST /rules/trials` 的 `cases` 含 1 至 20 个案例，至少一个案例的 `period` 与提案工资月相同。每例提供 `label,period,start,end,source`，标签去除首尾空白后须非空且唯一。`source.employments` 为 1 至 20 笔，`source.roster` 按雇佣一一对应，`source.evidenceRef` 填写试算依据，`source.baselines` 最多 500 笔。案例来源不能附导入或地区核定编号、选源记录、权威标志或手填法定来源。
2. 仅受控预演接受 `cases[].regionalExamples`，与本例 `source.sources` 合计最多 500 笔。`employmentId` 必须属于本例且与案例日期有交集。同一雇佣的同一 `inputCode` 最多一笔。`amount` 是最小货币单位的非负十进制整数字符串，范围为 `"0"` 至 `"9223372036854775807"`。禁止小数、前导零、符号和空白。不得从员工核定台账预填或把“不适用”填成零。
3. 输入须由现行方案或候选方案中启用的工资项目直接引用，标识、单位和性质必须匹配。仅登记在输入字典中或只被公式间接引用无效。两方案按各自声明取用同一组假设金额，新增和回退的项目只在引用它的版本中试算。
4. 每例 `expectations` 最多 20 笔，按雇佣填写实发、应发或成本预期。`itemExpectations` 按 `employmentId,itemCode` 唯一定位，指定预期金额 `amount` 或预期状态 `state`（`absent`、`notApplicable`）之一。`inputCode` 指向输入，`itemCode` 指向工资项目。提案的 `allowedItemCodes` 最多 1,000 项且不得重复。修改方案输入集合时，系统将两个版本的全部项目纳入影响范围，须一并核对允许范围和逐项预期。
5. 提交的 JSON 超过 1 MiB 返回 `413 BODY_TOO_LARGE`。示例中夹带额外字段或将金额传成 JSON 数字返回 `400 INVALID_JSON`。金额字符串不符合约束、归属不符或重复输入返回 `400 PAY_INVALID`。预演未通过时不得提案。

下方为单个案例中的字段片段。假设员工扣减 1.00 元、单位负担 2.00 元，仅用于验证项目性质和预期结果。

```json
{
  "regionalExamples": [
    { "employmentId": "case1", "inputCode": "cn-fund-employee", "amount": "100" },
    { "employmentId": "case1", "inputCode": "cn-fund-employer", "amount": "200" }
  ],
  "itemExpectations": [
    { "employmentId": "case1", "itemCode": "EMPLOYEE", "amount": "100" },
    { "employmentId": "case1", "itemCode": "EMPLOYER", "amount": "200" }
  ]
}
```

旧案例省略 `regionalExamples`，按原始来源复演。旧服务未声明支持时不得将示例改填普通来源。正式工资按已批准来源中的 `regionIds` 回读核定，示例金额仅用于案例及其复核证据。存储和批准流程见 [PAY 数据设计与流程](../../dataflow/modules/PAY-db-and-flow.md)。

## 已确认工资的业务名称与财务核对

1. `GET /api/v1/payroll/scopes/{scope}/batches` 沿用原分页、账套及逐人授权。可见的 `summary` 附带可选 `planName`、`planBusinessVersion`、`planEffectiveFrom`、`planEffectiveTo`。四项都来自该次试算，末日不含。名称沿用冻结方案的业务标识，只有内部编号时，页面用工资编号区分。缺少完整说明时不猜名称。草稿、发布岗或只获门店授权的用户不据此取得逐人摘要。
2. `GET /api/v1/payroll/scopes/{scope}/batches/{batch}` 对有整账套财务权限的本次已确认工资，可在 `confirmed` 中返回 `roster` 和 `itemLabels`，分别为同次员工的工号姓名、雇佣关系及按项目编号查找的薪项名称。无金额的已核状态也可有名称。未能确认身份或同版项目时省略该项。纯财务仍拿不到 `current` 及核算输入，兼岗查看旧修订不借新版本名称。
3. 更正工资导出须先按用途预览。工资总表、门店工资表为本次净差，双方核对及成本表为本次变动，个人打印表为更正后累计。原有模板、预览校验、文件权限、摘要及历史不变。文件生成和下载均不代表已交接、已支付或已发布工资单。

## 工资单发布前核对

`GET /api/v1/payroll/scopes/{scope}/batches/{batch}` 在当前已确认范围具备整账套发布权限和所需放行时可附 `publication`。`revision` 是已确认的工资版本，`copies` 是将按雇佣发出的工资单份数，`latest` 表示该确认仍是最新。仅发布权限不增加姓名、金额、逐人结果和快照。没有发布信息、无法确认最新版或读取任务失败时请刷新核对。

核对期间、版本、份数及发布范围后，确认同版工资单为初始待办才能执行 `POST .../batches/{batch}/actions/publish`。沿用既有命令和服务端放行条件，办理前再次检查最新确认及任务。回读状态不明时先核对历史，不自动重发。已发布工资单的单份撤回和重新发布沿用原授权查询。

## 隔离工资报表名称

工资报表的预览、生成、下载沿用原接口。仅预置的三套隔离工资账套，工作簿的发薪主体使用管理端同款中文名并标明测试环境。两侧核对表在原 A 至 E 列之后可另有 F 列「项目名称」，取同版已确认的本侧薪项。接口中的发薪主体、项目编号、确认版本、文件范围及归档引用不变。正式模板和已生成文件保持原状。

## 本人工资单扣款依据和异议进度

- PAY-13、14、15、17。`GET /api/v1/payroll/scopes/{scope}/payslips?period=YYYY-MM` 沿用本人和原单发布校验。已发布工资单的个人扣项可附带 `items[].calculation.statutory`，金额仍取原个人扣项，所有金额字段按最小货币单位的十进制字符串传输。
- `category` 为 `contribution` 或 `mpf` 时，`appliedBase` 表示原核定采用的基数，`employeeRatePPM` 表示个人费率的百万分比。强积金另列 `employeeStatus`。免缴或低于起点须有对应核定，不能从零额推断。
- `tax` 给出累计起日 `cumulativeStart`、累计应纳税所得额 `taxable`、累计应纳税额 `cumulativeTax`、上期以前已扣合计 `priorWithheld`、普通工资累计差额 `ordinaryDue` 和另计奖金税额 `bonusDue`。差额允许为负。没有可核验依据则省略扩展字段，不以当前规则补算，不返回单位费率、企业成本、规则原件或复核材料。
- 本人入口同时读取工资单、变更通知和 `GET …/disputes?period=YYYY-MM&view=mine`。金额及通知均读取成功才展示原工资，任一请求被拒绝时不保留该次内容。仅历史进度服务暂不可用时，已核实的工资仍可查，并提示刷新进度。撤回、替代时仅展示通知与员工可见的问答。
- `POST …/payslips/{batch}/{employment}/disputes` 绑定原工资和选中项目，成功后定位新问题。管理端异议查询另返原单当前 `publicationState`，用于区分已发布、已撤回和已被替代。未知时显示待核实。`view=mine` 不附此管理字段或员工名、工号及后台项目名。复核岗经 `POST …/disputes/{id}/resolve` 答复，工资更正和发布是独立操作。

### 内地缴费说明与异议项目

- 本人已发布工资单的 `contribution` 核对通过时可另返回 `originalBase`、`minBase`、`maxBase` 或 `uncapped=true` 及 `baseAdjustment`。后者区分原基数不变、按下限或上限计缴，分别为 `unchanged`、`minimum`、`maximum`。等于边界未调整时仍为不变。个人费率和实扣为零仍可查看。
- `tax` 可增加 `cumulativeIncome`、`cumulativeDeducted`、已启用且可核对的 `cumulativeCredits`、`taxMethod`（`progressive` 或 `quick_deduction`）及 `bonusTreatment`（`aggregate`、`separate`、`zero` 或 `not_applicable`）。不返回或反推未记录的命中税档。
- 异议请求和结果的可选 `specificItem=true` 只与 `project=general` 一起使用，表示确实选中了原单中这个同名项目。省略或为假时 `general` 仍是整单。其他项目仍用原编号。校验原雇佣、人员、个人分录及发布状态，不能对单位承担提问。界面显示原单项目名，同名不同项目按该单顺序区分。原单不可见时，进度只在可见的问题范围内编号。

## 经办选方案和核对地区台账

- `GET …/versions?kind=plan&period=YYYY-MM` 的已审批行向整账套工资经办追加可选 `planLabel`。从同一版摘要校验通过且适用于该月的正文提取业务名称、业务版本和生效区间。未通过校验、非经办、仅门店权限或未批准的版本不附加此字段。原有配置和方案审批岗位的正文授权独立。选中仍传原方案键及版本标识。
- `GET …/regional?period=YYYY-MM&view=ledger` 的 `ledger.contributions[]` 以个人或公司各自的应缴、实缴、差额为准。筛选只读同一次已授权查询，每项单独判断，不跨项目或跨人轧差。没有实缴或差额时不推断缴费结果，未核定应缴、不适用或明确豁免的缺失实缴不作欠缴。
- `GET …/regional/{id}` 的香港法定给薪详情使用原 `proposal.hkPay.wageFacts.eventKind` 及 `result.hkPay.wage`。审批材料和结果同版匹配才合并展示。`averageExact` 为每单位的最小货币单位分数，展示时换算，有精度损失时明示近似。应付仍取核定结果，页面不据平均数重算。

## 缴费项目名称与工资月进度

PAY-14 的 `cn.contributionPlan.rules[].name` 为可选签认中文名，最长 60 个字符，至少一个汉字，首尾无空白，禁止控制及非打印字符。缺失时沿用旧结构，省略空名称。结果 `cn.contributions[].name`、台账 `ledger.contributions[].name` 以及本人扣款依据 `calculation.statutory.name` 只沿用相应原核定的名称。方案候选 `name` 优先沿用本期已批方案标签。无标签时，可由本月同一参数一致的签认项目名生成个人扣款、公司承担两个名称。不同记录存在歧义时不按读取顺序指定名称。名称不参与金额计算。

工资月使用 `GET /regional?period=YYYY-MM&view=ledger`，按 `ledger.categories` 分项计算核定单数，合计按单去重，不含已替代版或雇主申报。前期个税的缴款差额不并入本期核定额。该查询没有返回本期实扣、受理、实际缴税或更正结果，页面提示分别核对。

## 香港雇主申报人工回执

以下路径相对于 `/api/v1/payroll/scopes/{scope}`。三个请求都必须传且仅传一个有效的 `period=YYYY-MM`。沿用统一身份、整账套权限、期间数据放行、自然人分离和命令审计。请求正文限 16 KiB，只传 JSON，不上传机构原件。

| 操作 | 请求 | 输入和响应 |
| --- | --- | --- |
| 查阅 | `GET /regional/{id}/filing-receipts` | 返回 `mode, regionalRevision, canRead, canRecord, items`。按登记版本倒序，含 `id, version, state, outcome, reference, evidenceRef, fileDigest, occurredAt, obtainedAt, reason, recordedAt, reviewedAt, reviewNote, canReview`。试点无本期职责时不会返回回执明细。 |
| 登记、退回后补正或另录更正 | `POST /regional/{id}/filing-receipts` | `commandId, expectedRevision, previousId, outcome, reference, evidenceRef, fileDigest, occurredAt, obtainedAt, reason, attested`。核定修订必须相同，首次前序编号为空，后续指向最新一笔。机构结果 `accepted` 或 `refused`，机构回执号和归档位置各不超过 120 字，说明不超过 480 字，明确确认已取得凭据。出具及取得时间为 RFC3339，依次不早于内部批准且不晚于登记。 |
| 独立复核 | `POST /regional/{id}/filing-receipts/review` | `commandId, expectedRevision, receiptId, decision, reason, fileDigest`。`verify` 由另一人另取原件并比对 SHA-256，`return` 填写补正原因且不提供摘要。 |

两类写入均返回本次记录的 `id, revision, state`。同命令重试仍检查当前授权，资料变化或已换版时不得覆盖。台账只增加 `eventDate, dueDate, filingState`，事件日和截止日以有效原件为准。`none` 仅表示有权查看的此版没有记录，`pending / returned / verified` 表示最近一次内部复核进度。未授权或未批准时省略进度。内部已核可能对应机构拒收。对外通道仍独立待授权。

## 地区核定的工资确认回查

`GET /api/v1/payroll/scopes/{scope}/regional/{id}?period=YYYY-MM` 按原有权限读取详情。月度台账仍只提供摘要，打开详情时才核对原版。没有新增入薪、申报或付款动作。

- 先检查平台会话、整账套 `intake` 或 `approveSource`、工资月数据放行。只有兼有整账套 `operate`、`confirm` 或 `finance` 的人，查看已批准或已替代的内地核定、香港强积金核定时才返回 `payrollUse`。普通复核、发布或门店授权不能单独读取。待复核、退回、雇主申报和法定给薪均不返回该字段。
- `state` 分为 `current`（含当前工资确认）、`historical`（仅历史采用）、`notFound`（未查到本版采用凭证）、`unverified`（依据不一致或不完整）、`notApplicable`（无适用扣项或单位费用）。后三种的 `entries` 为空数组。不能据空记录推定零元、未缴或漏扣。
- `entries[]` 只包含 `batchId`、`revision`、`confirmedAt`、`purpose`、`current`、`lines`。每行仅含 `inputCode`、`kind`、`amount`，更正另含 `change`。金额为原币最小单位的十进制整数字符串。`deduction` 表示个人扣款，`employer` 表示公司承担。更正采用确认后累计金额，变化相对上一次确认，未变也返回 `"0"`。姓名、其他薪项、全批工资和上次工资正文不在新增字段中。
- 当前版的个税实扣只取相符的 `cn-tax` 扣款。申报受理、缴税及更正回执仍需另核。点击查看工资会重新读取该账套当月有权打开的工资，不在网址、搜索历史或本地存储中写入人员或批次标识。

## 外部缴费回执

PAY-14、17。使用平台已授权会话，以下相对路径基于 `/api/v1/payroll/scopes/{scope}/regional/{id}/contribution-receipts`。选择内地缴费或香港强积金原核定。每个请求带唯一 `period=YYYY-MM`，按核定账套和工资月校验。接口不接收文件正文。

| 请求 | 业务处理 |
| --- | --- |
| `GET` | 返回 `mode, regionalRevision, canRead, canRecord, closed, items`。未授权不返回凭证。每项含侧别、版本、累计实缴、差额、凭证号、归档索引、原件摘要、出具、取得、登记及核实时间、说明、核实意见和 `canReview`。不返回人员标识。 |
| `POST` | `commandId, expectedRevision, previousId, code, side, paid, reference, evidenceRef, fileDigest, occurredAt, obtainedAt, reason, attested`。首次前序为空，此后指向本项目本侧最新登记。`side` 为 `employee` 或 `employer`。`paid` 为本期累计实缴，原币最小单位的非负整数字符串，必填且允许零。两个时间均用带时区时间，出具不晚于取得，取得不晚于当前时间。确认取得原件后发送 `attested=true`。 |
| `POST /review` | `commandId, expectedRevision, receiptId, decision, fileDigest, reason`。`verify` 重新选择相同原件核实，`return` 退回时不附摘要并说明原因。服务端排除同一自然人自审。 |

写请求返回办理回执，客户端以本次登记编号、版本和状态核对原版历史后刷新台账。重复的同一命令仍需验证权限和原版。旧版、关账、前序不符、同侧待核重复、已用原件或编号冲突均不得静默覆盖。退回后可补正，同一文件可核对多个项目或双方。

`GET …/regional?period=YYYY-MM&view=ledger` 的 `ledger.contributionAccess` 为 `allowed` 或 `restricted`，无适用项目可省略。`contributionClosed` 为真时缴费只读。`contributions[].employeeReceiptState / employerReceiptState` 各取该侧最新登记状态 `pending / verified / returned`。实缴和差额只取该侧最新核实值，无已核回执时用原核定。无专项授权只提供原核定，不提供回执进度和新实缴。核定详情、已确认工资及对外付款状态保持原貌。

## 工资预检的签认项目名称

PAY-05、14。单方案和拆批预检的 `sourceChecks[].contributionName` 可选。仅当本次所选的核定、任职、期间和项目能唯一定位到已签认名称时提供。预检页面按个人扣款和公司负担分别呈现，仅用作检索及阅读。无原件或存在歧义时沿用通用名称，审批依据保持原值。

## 工资办理记录与分配换版

`GET /batches/{id}?revision=1` 沿用批次详情授权与工资月放行。省略修订时读取当前工资。以下两项为可选字段，不影响原工资、审批命令和冻结摘要。

- `current.history` 是所选工资版本的实际业务步骤。`action` 依次使用 `queue_trial`、`submit`、`reject`、`approve`、`withdraw` 或 `confirm`。`createdAt` 为原操作时刻，`reason` 为该步说明，可缺省。启动试算仅代表请求已排队。只返回本版已记载的动作，未记录时省略整个字段。不含操作人、事件标识或其他岗位的办理内容。仅具财务、发布或门店权限的人员没有此字段。
- `assignmentIssue.id` 指向锁定本批次依据的分配申请。`changed` 只列经核实已有批准替代版的 `plan`、`source` 或 `template`。方案按子批实际方案判断，来源和模板按整组核验。仅有整账套经办或复核权限、仍能查原分配且资料齐全的未锁薪当前批次返回。已锁薪、已撤销、更正或历史版本不返回。原件缺失不推断换版。
- 看到换版提示后，从详情打开原申请。待复核工资允许退回，原经办可以撤回尚未锁定的待批或已批准工资。整组撤回及仅撤未确认批次由原分配接口决定。批次命令期间收到 `409 PAY_ASSIGNMENT_BINDING` 时先刷新核对，不循环试算。普通未绑定的工资沿用核准资料重算。
- `POST /batches/assignments/{id}/actions/create` 或撤回成功后，申请单回读等待父级列表刷新结束。回执与详情未核对一致前禁用旧操作。读取失败只重试读取。切换账号、工资月、账套或权限时取消前次定位。
- 两侧财务预览接口仍只提供汇总。整账套财务可在同版已确认明细和预览总数、扣项、单位承担分别一致时按项目核对。展示依据是 `confirmed.processed.lines` 及同版 `confirmed.itemLabels`。不得取累计数、其他版本或另一员工的名称补缺。未调整工作簿列或文件取件权限。

## 本人缴费项目适用说明

PAY-13、14。`GET /api/v1/payroll/scopes/{scope}/payslips` 的 `items[]` 为本人可查看的已发布工资单。新增可选 `notApplicableContributions?: string[]`，仅返回内地本人当期已核定不适用的缴费名称，不含金额、编号、费率或公司信息。没有符合条件的清单时省略，不能推定免缴。无新增授权和写接口。

已核为零的缴费仍在工资单原有 `items[].items[]` 金额明细中，沿用原项目编号、名称和 `calculation.statutory` 依据。无金额说明不参加汇总、项目金额异议或凭证导出。撤回、被替代或无权查看的工资单不增加任何可见信息。

## 财务关账和工资交接

以下接口沿用 `/api/v1/payroll/scopes/{scopeId}` 及原岗位授权。

- `GET /closures?period=YYYY-MM` 仅财务职责行可有 `financeExposure`。`GET /closures/objects?period=YYYY-MM&kind=finance&subjectId=…` 先核对对象归属再返回所选雇佣的摘要。未选对象的已办记录列表不逐人返回统计。原状态、修订和期间状态仍独立。
- 四个非负整数字段 `remaining`、`occupied`、`overpaid`、`uncoveredOccupied` 分别统计扣减已结和占用后仍有余额、有占款、超付、超额占用的资金记录。可交叉。`invalid` 只在已结或占用为负时返回，异常行单列。缺失摘要或数字异常显示待核。金额、姓名和收款资料不在摘要中。影响清单沿用原列，`fundingExposure` 行使用上述状态名，零项不出行。
- `GET /funding-options?period=YYYY-MM` 仍先校验发薪候选授权。当前确认是已核实的更正且有权查看工资关账时，才可返回 `rootBatchId`。工资关账按原正式批次，财务关账按实际雇佣。关账专岗不得因此查询发薪名册。手动刷新同时重读已有权访问的名单，丢弃旧上下文的结果。
- `POST /closures` 原有期间和单对象办理命令、原因、修订及独立授权不变。摘要是核对提示。办理失权或版本冲突后清除原表单和摘要。工作项按原有证据展示，财务文件和历史下载同时核对工资确认与文件授权。界面下载名区分正式工资、本次净差和更正后的累计工资，不改模板。
- 平台内嵌薪酬路由与独立服务的处理时限统一为 10 秒，保留更短的上游截止时间。可识别的截止时间超限返回 `504 PAY_TIMEOUT`、中文提示和请求编号。真实写入结果须刷新原单核对，不能据超时自动重提。其他业务错误保留原分类。

## 普通工资实发待核

在正式普通工资逐人试算结果 `current.result.issues` 中，`REGULAR_NEGATIVE_NET` 表示当前任职实发小于零，带 `employmentId` 与中文核对原因。保留原分录、实发和成本。工资列表不以含待核的总额报完成。已有未确认试算读取当前详情时也会得到该提示，无需修改原记录。提交、复核通过与确认分别校验，命中时按原阻断错误返回。退回和撤回遵循原岗位和状态。该项不改变零实发、已锁历史、对照试算和更正净差。

## 核定资料的可查工资月

经办或复核在「社保与薪税」主动展开时，读取 `GET /api/v1/payroll/scopes/{scope}/regional-periods`。沿用台账整账套权限，不接受查询参数。按账套和逐月数据放行确定可查月份，无记录返回空数组。只返回 `items[].period`（年和月，降序去重）及 `items[].categories`（类别数组），不传金额、人数、状态、员工、核定或凭据编号。撤权、未登录和试点未启用沿用原权限、会话及放行错误。

分类 `contribution`、`tax`、`mpf`、`wage`、`filing` 分别用于社保与公积金、个人所得税、强积金、法定给薪和雇主申报。同月可以包含多个类别，允许登记范围有待核实且尚无类别的空数组。核定、待核、退回和历史版本均可表明该月有资料。点月份后仍通过原工资月切换及草稿确认，台账明细重新请求并校验当月权限。

## 离职结算底稿

PAY-19，沿用 `/api/v1/payroll/scopes/{scope}`、当前会话与整工资组授权。路由（历史引用）和接口测试（历史引用）。试点按本月资料与核对放行。只承接人事已办结的外部交接单，不能代办人事、实际付款或以此改薪。

| 请求 | 业务输入及结果 |
| --- | --- |
| `GET /funding-options?period=YYYY-MM` | 选本账套当前有效的已确认工资与本人。无试算、影子或旧确认版 |
| `GET /exit-settlements/basis` | 必填 `period,batchId,employmentId`。返回工号、姓名、原币、当前确认版及 `confirmedNet,settled,priorPaid,occupied,available`，金额均为最小单位整数字符串。另付已含在已结中。待匹配另付、待核期初、归属未明、超额分别提示。`basisToken` 供送审一致性校验 |
| `POST /exit-settlements` | 整组资金经办提交 `commandId,period,batchId,employmentId,basisToken,externalRef,effectiveDate,arrangement,completed`。最后一项必须为真。当月日期用 YYYY-MM-DD。外部交接单号 1 至 80 字，结算安排 1 至 480 字。返回 `pending_review` 及新底稿编号和修订。不可提交金额 |
| `GET /exit-settlements` | 必填 `period`。`page` 从 1 开始，`pageSize` 默认 20、最大 100。`items,hasMore` 在历史范围核权后分页，返回当时依据、是否可复核和原意见。新金额须另查实时依据。拒绝重复或未知的筛选参数 |
| `POST /exit-settlements/{id}/review` | 另一自然人的整组资金审批岗提交 `commandId,expectedRevision,decision,reason`，意见限 480 字。`approve` 再读原确认和资金，`reject` 可退回已过期底稿。返回 `approved` 或 `rejected`。退回后重新登记一份，保留原件 |

写入经过雇主锁、权限复核、命令防重和审计。审批须有原范围和当前参与组的审批权。`PAY_EXIT_CHANGED` 要求重新核对，先退回旧待审底稿。`PAY_EXIT_DUPLICATE` 要求核对同一工资和交接凭据。均返回 409。完成复核只表明核实了该份底稿，付款还须按独立的收款资料、财务关账、既有指令和付款审批规则办理。

## 预支与应收核对

PAY-19 在 `/api/v1/payroll/scopes/{scope}` 下使用核对接口（历史引用）。资金经办或资金审批岗通过 `GET /funding-options?period=YYYY-MM` 选员工与已锁工资。金额以最小单位的整数字符串传输。

| 方法和路径 | 输入和返回 |
| --- | --- |
| `GET /recoveries` | 必填 `period`，可选 `page,pageSize`，从第 1 页开始，默认 20，最大 100。返回 `items,hasMore`，含登记时扣项、原单、核对说明、状态、复核意见和本人的操作权限 |
| `GET /recoveries/options` | 必填 `period,batchId,employmentId`。`items` 返回本次有效的 `obligationId`、项目名称与期间、工资已扣累计 `amount`、同项此前已核 `previous`、本次差额 `delta`、已关联原单 `linked`、待核标记与 `basisToken` |
| `GET /recoveries/originals` | 必填 `period,employmentId`。`items` 提供同任职已批、无待审且发生月不晚于所查月的凭据与已核累计 |
| `POST /recoveries` | 经办提交 `commandId,period,batchId,employmentId,obligationId,basisToken,externalRef,kind,occurredOn,originalAmount,reason,useExisting,expectedRecognized`。类型为 `advance` 或 `receivable`。新原单累计传零，已有原单原样带回。发生日期用 YYYY-MM-DD。由服务端计算本次差额，成功返回编号、第 1 版和 `pending_review` |
| `POST /recoveries/{id}/review` | 另一自然人的审批岗提交 `commandId,expectedRevision,decision,reason`。第 1 版接受 `approve` 或 `reject`。批准前重读本版工资及原单累计，过期仍可退回。返回第 2 版及 `approved` 或 `rejected` |

重复、原单不一致返回 409 `PAY_RECOVERY_DUPLICATE`，扣项或累计变化返回 409 `PAY_RECOVERY_CHANGED`。超出可核销范围返回 422 `PAY_RECOVERY_LIMIT`。本人审批、未获授权和未放行继续沿用现有权限控制。每次写操作按命令号防重并记审计，原凭据及其跨月口径见[数据流](../../dataflow/modules/PAY-db-and-flow.md#预支与应收的核对记录)。

## 档案进入本月缴费核对

沿用现有地区台账 `GET /api/v1/payroll/scopes/{scope}/regional?period=YYYY-MM&view=ledger`。薪资档案入口不预取员工缴费，进入后以当前用户、账套及工资月重新核权。汇总及项目定位复用本次返回的整月台账，不分人取数。查看原单仍通过当前权限读取原核定详情。详见[汇总口径](../../dataflow/modules/PAY-db-and-flow.md#地区缴费项目汇总)。

## 内地缴费首次登记

沿用 `POST /api/v1/payroll/scopes/{scope}/regional`。经办传 `kind=cn`、`firstContributionOnly=true`、`period`、`rosterVersion`、`commandId` 及 `cn`。首次标记在外层，由页面根据办理方式指定。签认文件不接受此标记，旧请求省略，原摘要保持不变。

- 已批名单限定真实法人、工资组、任职和工资月，币种人民币。`scope.region` 填 2 至 40 个汉字的参保地区，`relationship` 为含汉字的用工关系，计划与事实必须一致。后续内地完整文件可用同一地名或原有编号，香港不变。
- `contributionPlan` 必填版本、规则凭据、覆盖核定期的有效期间和舍入方式。每个险种的适用关系列表只含当前关系。中文表单仅用八项名称和编号（历史引用）对应的项目。费率采用整数百万分比，金额为整数字符串分。页面输入百分数和元，截止日含当天，传输时转为不含截止日。
- `contributionFacts` 逐项绑定编号和签认依据。`known` 保留含零的基数，`not_applicable` 不能带基数。首次不接收实缴、回执或税资料。后续走原缴费回执和独立核实流程。
- 结构冲突返回 400 `PAY_REGIONAL_FIRST_INVALID`。首次登记时该任职在同一法人本月已有待审或已批准核定则返回 409 `PAY_REGIONAL_FIRST_EXISTS`，不返回其他工资组的单据。相同请求按原幂等协议处理。核算资料待核时读取 `blocked` 原因，`pending` 由另一人复核，批准后按原接口加入来源。

## 薪酬工作区与缴费对账

- 工资核算和独立复核沿用按账套和工资月分页读取工资批次、按批次读取工资及交接任务的接口。详情回读需匹配批次、期间、币种、用途、修订和状态。无本月工资时仅有名册权限的经办能读准备名单。核算、复核与锁薪命令仍在原办理页进行。
- 薪资与规则沿用名册、薪资审批及适用地区核定台账。进入社保或强积金窗口按已授权台账逐项展示，点击详情读取原核定，先验证所选编号、账套与工资月。查月份才读月份索引。输入金额核对差额不会发起写请求。
- 发放与关账复用确认版、交接任务和财务报表预览。办理时回到同一批次再校验。成本分析复用已授权的明细或汇总接口，无明细授权不会展示成本表导出动作。

## 工资草稿与试算冻结的两次核对

- `POST /batches` 仍只建立草稿。普通建批或对照建批未收到有效回执时，HR 先查本月记录。同一标签页和登录身份重新选取完全相同的账套、月份、期间、用途及三组业务键与批准版本，前端复用原命令号。后端按原幂等协议返回同一批次。成功回执或明确拒绝后移除本次记录。新申请允许独立建批。浏览器只保留输入摘要和随机命令号，退出登录清除。离开标签页、禁用存储或更换经办人后，需从已建批次核实，不能假设跨会话去重。
- `GET /batches/options?period=…` 返回 `items`，支持冻结核对的服务同时返回顶层 `trialBasisGuard: true`。经办最后一次重新核对与界面显示的批准版本相同，才调用 `POST /batches/{id}/actions/trial`。有能力标记时在动作体附加 `expectedBasis`，内含 `planVersionId`、`sourceVersionId`、`templateVersionId`。未声明支持的服务沿用旧请求，界面保留命令前核对。切换批次和动作不能复用此前的能力判断。
- 服务端在同一试算事务内按键解析现行批准版，冻结前逐项与请求比对。三项不齐或在其他动作上传入返回 400。已换版或无对应批准版返回 409 `PAY_TRIAL_BASIS_CHANGED`，不建立试算修订、不写入队列。前端清除勾选、再读批准资料，需人工核对后再试算。拒绝时不自动降级重发。旧调用未提供该字段时保留原请求指纹与回执。该检查覆盖方案、计薪来源、财务模板，员工档案、地区核定与已分配子批仍走各自校验。
- 真实浏览器与部署验收要区分现有服务和新构建。现有服务若不声明能力，只能证明旧接口路径。新保护需使用升级后的平台验证，切换前先备份，保留现有演示进程。
