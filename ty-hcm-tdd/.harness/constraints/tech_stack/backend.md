# HCM HCM 后端约定

[总蓝图](../TECH_STACK.md) · [前端](frontend.md) · [后端操作手册](../../skills/go-wind-admin-backend/SKILL.md)

## 1. 路径和版本

本项目根目录 `src/backend`。第 2 节列出同级 Holo 的参考路径。当前 HR 的 go.mod 声明 Go 1.25.7、Protobuf Go 运行库 v1.36.11、Kratos v2.9.2、Ent v0.14.6、Wire v0.7.0。正式接入须复核 go.mod、go.sum、工具版本与可重现生成结果。禁止从另一个工程合并依赖清单或配置。

## 2. 从组织查询验证分层

| 参考文件 | 可复用的约定 |
| --- | --- |
| `api/protos/identity/service/v1/org_unit.proto` | 源领域 OrgUnit、ListOrgUnitResponse 等，主键 uint32，items 与 uint64 total。更新含 id、data、updateMask |
| `api/protos/admin/service/v1/i_org_unit.proto` | 管理端 BFF 绑定 `/admin/v1/org-units` 和 `/{id}` 子路径，声明 HTTP 方法及 body。仅为参考组织契约 |
| `app/admin/service/internal/service/org_unit_service.go` | Kratos service 验证请求、身份、完整授权和状态，调用仓储并映射错误。创建、更新可能返回空消息，页面需要重新查询 |
| `app/admin/service/internal/data/org_unit_repo.go` | repo 负责查询、更新条件、批量加载关联、事务和错误传递。禁止循环逐人查库 |
| `app/admin/service/internal/data/ent/schema/org_unit.go` | Ent 手写 schema 映射 `sys_org_units`。HR 生效历史、任职和审批留存需先设计，禁止直接把平台当前组织当历史名册 |
| `app/admin/service/cmd/server/main.go`、`wire.go` | Holo 的入口与依赖装配参考。HR 启动依当前 `main.go` 及 [本地基线](../../../src/backend/BASELINE.md) 核对，不沿用外部运行配置 |

## 3. 数据与生成

PostgreSQL 承担正式事务。配置通过环境注入，测试使用隔离库和合成数据。Ent 管新增模型，审批执行须同时核验当前授权、状态和期望修订，事实、审计、任务及业务唯一性在同一事务或可恢复的交接机制下成立。外部副作用先持久化投递意图。禁止以本地回滚推断外部已撤销。

在 `src/backend` 使用 `pwsh -NoProfile -File scripts/generate.ps1 all`，可分别选择 api、openapi、ent、wire、ts。[生成脚本](../../../src/backend/scripts/generate.ps1)当前只选择 protos/hcm 与 protos/admin，[TS 模板](../../../src/backend/api/buf.ts.gen.yaml)输出到 api/generated/hcm。复用时先核对 identity、permission 等依赖，再调整必需的生成范围并验证新增方法。修改定义或 provider 后检查生成差异。`api/gen/go`、Ent 生成目录（schema 除外）、`wire_gen.go` 及生成的 HTTP 文件禁止手改。

## 4. 验证口径

- 仓储测试先用隔离 SQLite 或项目测试工具验证约束。涉及并发、锁、迁移和金额时增加 PostgreSQL 真库回归。service 用 Fake repo 覆盖业务分支。测试工具和数据库须在项目接入时验证可用性。
- 后端根的候选命令为 `go test ./...`、`go vet ./...`、`make lint`。集成时按同一版本验证启动、成功、非法参数、拒绝、撤权、重复提交、并发冲突和重启回读。
- 记录请求样例、响应、状态、来源修订及持久化结果。先验证再发布接口文档。既有平台契约与拟接入的 Holo 能力分开记录。

## 5. 参考实现和目标的差别

- 源组织服务有 7 个 RPC，管理端只公布 5 个 CRUD。Count、BatchCreate 的存在不授予浏览器调用权。服务注册在 `internal/server/rest_server.go`，注入见 `cmd/server/wire.go` 及两层 provider。注册认证授权中间件不证明策略已经生效。
- 参考组织 ID 是 uint32，列表的 uint64 total 在 OpenAPI 标为 string，生成的 TS 类型却为 number。树根数量不等于节点总数。平台示例未给组织更新定义 HR 的乐观锁字段。不得靠 allowMissing 绕过更新前的存在性检查。
- 模块计划须明确仓储测试、Fake repo 和 PostgreSQL 隔离运行方法，测试材料不从旧业务数据复制。

## 6. 组织、成员和角色复用要求

1. **核实本地基础。** [组织单元](../../../src/backend/app/admin/service/internal/data/ent/schema/org_unit.go)、用户和角色的手写 Ent 定义沿用九域基线。对照原仓补齐岗位、成员与组织、成员与岗位的关联及依赖。现有 [HTTP 注册](../../../src/backend/app/admin/service/internal/server/http.go)只有 HcmPlatform。移入服务时使用本项目的入口与 Wire 装配，不另起一套认证或数据库。
2. **先验证读链。** 两层 Protobuf 引用正确的组织、岗位、用户及角色定义。补齐必要的生成输入和 provider，前端只接验收通过的生成物。列表、父节点、路径、总数与选择器先按当前企业、账套、日期和完整授权过滤，再排序分页。无权对象不得通过计数、错误或附件泄露。
3. **在通用服务约束写操作。** 组织 ID 保持稳定。沿用企业内编码唯一、同一上级下名称及路径的索引，不能将跨账套同名组织合成同一条。移动须防环并检查新旧父节点、后代、授权和预约变更。对并发请求原子校验修订和幂等性。禁止缺失即新增或级联删除。当前组织和生效历史沿同一编号追溯。
4. **分开角色目录和权限修订。** 以[四种受保护编码](../../../docs/prd/backend-prd.md#role-policy)核对企业角色，缺少、重复或编码不符须阻止受影响授权并记录。列表、导入、分配、审批和管理写入均拒绝第五角色。角色定义不可变，权限版本可调整。恢复模板也须验证可转授上限、本人增权、跨账套影响、预览版本和审计。普通成员操作不得授予管理资格。
5. **切换验收。** 原有 [角色写入](../../../src/backend/app/admin/service/internal/roles/change.go)及全部调用方纳入迁移。冻结旧配置后按成员逐条核对原授权、拒绝、审批、时段和预约范围。旧编码只读保留，未决项阻止切换。用旧请求和新接口分别验证拒绝、重放、回退及历史可查。详见[组织计划](../../../plans/205963-20261218-plan.md)。
