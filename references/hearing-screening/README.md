# 听力筛查源码与 HR 技术底座

从 [HR 移交索引](../../HANDOFF.md) 进入后，查通用组织与权限先看 [platform](platform/src)，查听筛业务及接口差异看 [screening](screening/src)。两个目录均含实际源码。HR 继续使用仓库根目录的 [src](../../src)，无需启动听筛项目。

## 本机如何使用

本机同级的 Holo 听筛仓库（holo-auri-care）有两个相关版本。表中短版本号供对照本机工作记录，下载后不需要上游仓库、提交历史或子模块。

| 对应版本 | 本次交付 | 用途与证据 |
| --- | --- | --- |
| 13292f8c，2026-07-06 | [九域基线](platform/src/backend/api/protos)，Go 后端和 Vben 管理端 | HR 提取通用组织、身份、权限和组件的起点。见 [原许可说明](../../src/THIRD_PARTY_NOTICES.md)、[组织读取第一行](../../src/backend/app/admin/service/internal/directory/org.go#L1)、[岗位第一行](../../src/backend/app/admin/service/internal/directory/position.go#L1) |
| bac0d093，2026-11-26 | [十八域快照](screening/src/backend/api/protos)，含管理端、移动服务、用户端、门店端和设备采集器 | 本机 dev 工作树核对时与该版本一致。早期独立示例 technical-foundation 的 README 第 5、65–68 行以此解释 Kratos、Wire、Ent、Vben。HR 另对照了组织、岗位的 Count 错误处理，见 [复用对账](../../docs/dataflow/modules/Holo-205963-复用与对账.md) |

- **实际依赖**。根 [Go 模块](../../src/backend/go.mod)、[前端工作区](../../src/frontend/admin/vue-vben/pnpm-workspace.yaml) 和包清单没有指向同级听筛项目的本地依赖。Go 模块名相同，各自的 go.mod 决定导入路径。不要把三棵源码树合入同一个 Go 工作区。
- **复制与改造**。以本次交付前的 HR 主线为准，按同路径、相同 Git 文件内容核对，九域版与 HR 有 14 份 Ent schema 相同，包括 org_unit、role、user。历史对账表的 13 份是当时的启动基线。页面沿用路由和部分控件，HR 已加入账套、组织有效期、人员任职与授权控制。下方四个 HR 页面开头都注明了复用关系。
- **设计参考与规划**。旧 HR 需求审阅记录（2026-12-14）仅核对管理菜单、人员查询、登录授权。独立示例用手动组装与显式路由演示分层。后续 [技术蓝图第 77 行](../../.harness/constraints/TECH_STACK.md#L77)、[205963 核对记录](../../plans/205963/tasks/0001-205963-task.md) 列出筛选边界。计划、参考页面和静态比对均不能证明已联调或业务验收。旧审阅稿、独立示例和本机归档未随本目录分发。

## 从哪几处看代码

| 主题 | 听筛通用平台 | HR 当前实现 |
| --- | --- | --- |
| 组织 | [接口](platform/src/backend/api/protos/admin/service/v1/i_org_unit.proto) · [Ent](platform/src/backend/app/admin/service/internal/data/ent/schema/org_unit.go) · [页面](platform/src/frontend/admin/vue-vben/apps/admin/src/views/app/opm/org_unit/index.vue) | [组织逻辑](../../src/backend/app/admin/service/internal/directory/org.go) · [页面](../../src/frontend/admin/vue-vben/apps/admin/src/views/app/opm/org_unit/index.vue) |
| 岗位 | [查询](platform/src/backend/app/admin/service/internal/data/position_repo.go) · [页面](platform/src/frontend/admin/vue-vben/apps/admin/src/views/app/opm/position/index.vue) | [岗位逻辑](../../src/backend/app/admin/service/internal/directory/position.go) · [页面](../../src/frontend/admin/vue-vben/apps/admin/src/views/app/opm/position/index.vue) |
| 用户 | [定义](platform/src/backend/api/protos/identity/service/v1/user.proto) · [列表](platform/src/frontend/admin/vue-vben/apps/admin/src/views/app/opm/user/list/index.vue) | [账户目录](../../src/backend/app/admin/service/internal/accountdirectory/directory.go) · [列表](../../src/frontend/admin/vue-vben/apps/admin/src/views/app/opm/user/list/index.vue) |
| 角色 | [定义](platform/src/backend/api/protos/permission/service/v1/role.proto) · [页面](platform/src/frontend/admin/vue-vben/apps/admin/src/views/app/permission/role/index.vue) | [授权](../../src/backend/app/admin/service/internal/directory/access_admin.go) · [页面](../../src/frontend/admin/vue-vben/apps/admin/src/views/app/permission/role/index.vue) |
| 服务组装 | [Wire](screening/src/backend/app/admin/service/cmd/server/wire.go) · [HTTP 注册](screening/src/backend/app/admin/service/internal/server/rest_server.go) | [启动](../../src/backend/app/admin/service/cmd/server/main.go) · [Wire 生成代码](../../src/backend/app/admin/service/cmd/server/wire_gen.go) |
| 请求链路 | [启动](screening/src/frontend/admin/vue-vben/apps/admin/src/bootstrap.ts) · [请求客户端](screening/src/frontend/admin/vue-vben/apps/admin/src/transport/rest/request-client.ts) | [启动](../../src/frontend/admin/vue-vben/apps/admin/src/bootstrap.ts) · [目录协议](../../src/backend/api/protos/admin/service/v1/i_directory.proto) |

想复查两版的差异，可比较 [组织 Count](screening/src/backend/app/admin/service/internal/data/org_unit_repo.go#L91) 和 [岗位 Count](screening/src/backend/app/admin/service/internal/data/position_repo.go#L78) 与 platform 下同路径。十八域版区分空请求与过滤器构造失败。HR 仍须在服务端独立执行授权与账套过滤。

## 换电脑查看

1. 在 GitHub 打开 [仓库](https://github.com/osborn-studio/ty-hcm)，可在提交记录中选定交付提交，再从该提交的文件页下载 ZIP。解压到短路径，如 D:/hr。打开解压后的仓库根目录，可见 HANDOFF.md、src 和 references。无需登录听筛系统。
2. 在 references/hearing-screening 下选择一版，按上表对照另一个编辑器窗口中的 HR 源码。下面的 PowerShell 命令在解压后的仓库根执行，只读取文件。两行摘要应相同。

~~~powershell
$schema = 'src/backend/app/admin/service/internal/data/ent/schema/org_unit.go'
Get-FileHash $schema
Get-FileHash "references/hearing-screening/platform/$schema"
~~~

3. [SHA256SUMS.txt](SHA256SUMS.txt) 按相对路径列出两棵源码树及附加许可，适用于 GitHub ZIP 原始字节。使用 Git 检出时自动换行转换可能改变文件摘要。需要复用时单独复制选定版本，先比对接口、模型和权限约束。HR 的依赖锁、配置与迁移由 HR 自己维护。

## 工具与配置边界

- **只读对照**仅需文本编辑器。两个后端模块均声明 Go 1.25.7，含 go.sum、[Buf 模块与锁文件](screening/src/backend/api)、Proto、生成的 Go 和 TypeScript 客户端、Wire、Ent、OpenAPI。采集器自带 [Go 1.26.4 模块](screening/src/collector/go.mod)。重新生成需要 Buf v2 配置兼容的 CLI、Protobuf 和各 buf.*.gen.yaml 指定的插件。原 Makefile 部分安装命令使用 latest，生成工具未全部固定。请保留现有生成物。
- **管理端**见 [package.json](screening/src/frontend/admin/vue-vben/package.json)。Node 版本文件写 20.14.0，包管理器为 pnpm 10.19.0。独立副本中审阅安装脚本后可在 vue-vben 内用 pnpm install --frozen-lockfile 准备依赖。postinstall 运行各包 stub，unbuild 从 scripts/vsh 和 scripts/turbo-run 的 src/index.ts 生成 dist/index.mjs。归档不含 dist。管理端构建脚本为 build:antd。[用户端](screening/src/frontend/app) 与 [门店端](screening/src/frontend/store) 分别使用各自的 pnpm-lock.yaml 和 uni-app 工具链。小程序构建需自有 AppID 和开发工具。
- **隔离配置**。参考 [管理服务模板](screening/src/backend/app/admin/service/configs)、[移动服务模板](screening/src/backend/app/admin/service/configs-mobile)、[管理端变量](screening/src/frontend/admin/vue-vben/apps/admin/.env.example)、[采集器模板](screening/src/collector/config.example.yaml)。模板仅示字段结构。若以后在独立环境恢复，需另配 PostgreSQL、Redis、对象存储、认证签名、端口、跨域、前端代理与可选地图和小程序服务。用户端和门店端用 VITE_API_BASE_URL。浏览器可见的 VITE 变量不能存放服务端秘密。初始化凭据、静态签名材料、微信凭据和设备密钥均需独立安全配置，源码中的空值不能直接启用。
- **禁止直接接入 HR**。保留 HR 四角色、账套权限、人员与任职规则。不要引入租户运营菜单、行业首页、开发鉴权旁路、默认策略、初始化用户、筛查记录、健康报告、设备采集、微信登录或门店核销。禁止连接原环境、真实设备或实际数据。保留的运行代码仅供阅读，未经运行安全验收。

## 公开范围与许可

两版保留各自的原始 MIT 声明（[platform](platform/src/LICENSE) · [screening](screening/src/LICENSE)，Copyright (c) 2023 Bobo）、代码原有署名及 [Vben MIT](licenses/Vben-MIT.txt)。另附 [Apache 2.0](licenses/Google-API-Apache-2.0.txt) 供涉及的 Google API 定义查阅。报告和二维码代码使用 go:embed 引用两份字体，随附 [Noto Sans SC OFL](screening/src/backend/app/admin/service/assets/fonts/OFL.txt) 和 [Source Han Sans CN OFL](screening/src/backend/pkg/qrcodegen/fonts/OFL.txt)。各组件按原许可使用，未授予商标或业务数据权利。

| 处理范围 | 公开版本处理方式 |
| --- | --- |
| 两版前后端、行业业务实现与采集器 | 保留生产源码、工作区包、加载入口、协议、生成代码和锁文件。格式统一为 LF。保留公开依赖和回环示例。未附上游版本库、原包或历史记录 |
| 凭据、联系人、服务地址和客户端标识 | 移除原环境文件、运行配置及登记信息，替换内嵌值和生成协议中的联系信息，配置模板清空。移除部署目标和原镜像配置 |
| 数据和素材 | 排除数据库、初始化 SQL、造数脚本、测试与样例、医疗 XML、图片、图标、截图、日志、缓存、构建产物、设备台账、旧文档及私有工具配置。未附图片可能影响展示 |
| 命令入口 | 九域版缺失的 vsh.mjs 取自十八域版。两版均缺少声明的 turbo-run.mjs，按同仓 vsh 的转发方式补齐，仅转向安装时生成的模块。没有引入外部代码仓指针 |

本次仅做归档和静态核对。没有安装依赖、重新生成代码、构建、运行测试、启动服务或执行部署。外部依赖可用性、工具链兼容性、页面和登录流程均未验证。
