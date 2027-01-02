# 放到网关后面要改的代码

**状态：C1 到 C10 都已写好并合到 `codex/hrm-launch`。** 本文是改动前的设计，「现状」说的是提交 `49e6711`，2027-01-01 静态阅读后写成。行号以这个提交为准。仓库公开，域名用 `hr.example.com` 代替。

总的情况见 [overview.md](overview.md)。下文的后端路径都相对 `src/backend/app/admin/service/`。

## 先看这张表

| 编号 | 改什么 | 是否必须 | 依赖 | 大小 |
| --- | --- | --- | --- | --- |
| C1 | 监听地址可以配置 | 必须 | C4 | 小 |
| C2 | 能连部署库，同时防止连错库 | 必须 | 无 | 中 |
| C3 | 企业名称 | **不用改代码** | 无 | 无 |
| C4 | 认出真实来源地址 | 必须 | 无 | 小 |
| C5 | 健康检查接口 | 必须 | 无 | 小 |
| C6 | 登录次数限制 | 必须，对外开放前完成 | C4 | 中 |
| C7 | 停机时把手头的事收尾 | 建议 | 无 | 小 |
| C8 | 启动失败时说清卡在哪一步 | 建议 | C1、C2 | 小 |
| C9 | 建库许可的演练和签发工具 | 必须，没有它建不了库 | C2 | 中 |
| C10 | 菜单图标打进页面包 | 开启严格安全头之前必须 | 无 | 小 |

**顺序：** C4 → C1 → C2 → C5 → C6 → C9，之后 C7、C8、C10。每项单独一张任务卡、单独提交。C1 和 C4 改同一处，由同一人做。

**共用规则：**

- 不设新变量时，现在的本机用法一点不变。这是每一项都要有的第一条测试。
- 先写测试，看到它失败，再写代码。不改旧断言。
- 新方法不超过 20 行，参数不超过 4 个，配置项写中文注释。
- 编译和测试都要带 `GOEXPERIMENT=jsonv2`。代码用了 `encoding/json/v2`，不带会编译失败。

```bash
# 在 src/backend 下。数据库相关测试另需 PLAT_TEST_DSN 指向本机 plat_test
GOEXPERIMENT=jsonv2 GOWORK=off go test ./app/admin/service/internal/server/... ./app/admin/service/internal/localdb/... ./app/admin/service/internal/service/... ./app/admin/service/cmd/...
```

## 新增配置项一览

| 名称 | 例子 | 不设时 | 谁用 |
| --- | --- | --- | --- |
| `PLAT_LISTEN_ADDR` | `0.0.0.0:7788` | 和现在一样，`127.0.0.1:7788` | C1 |
| `PLAT_TRUSTED_PROXY` | `192.0.2.10/32,192.0.2.20/32`（示例地址） | 不信任任何转发头 | C4 |
| `PLAT_DB_TARGET` | `db:5432/hrm_trial` | 只认本机 `plat_dev` | C2 |
| `PLAT_DB_MARK` | `trial` 或 `production` | 不检查 | C2 |

都不是机密。`PLAT_LISTEN_ADDR` 沿用部署草稿里的暂用名，部署那边不用改名。

---

## C1 监听地址

**现状。** `internal/server/http.go:54` 写死 `127.0.0.1:7788`。56 到 59 行允许 `PLAT_DIRECTORY_PORT` 只改端口，写错时不报错，悄悄用回 7788。放进容器后，别的容器连不到。

**改法。** 新文件 `internal/server/listen.go`：

```go
// listenAddress 取监听地址。没有设置 PLAT_LISTEN_ADDR 时保持原来的本机规则。
func listenAddress(env func(string) string, directory bool) (string, error) {
	raw := env("PLAT_LISTEN_ADDR")
	if raw == "" {
		return localAddress(env, directory), nil // 原 54 到 59 行原样搬过来
	}
	at, err := netip.ParseAddrPort(raw)
	if err != nil || at.Port() == 0 || at.Addr().Zone() != "" || !directory {
		return "", errListen
	}
	// 对本机以外开放时，必须先说明信任哪个代理。
	if !at.Addr().IsLoopback() && env("PLAT_TRUSTED_PROXY") == "" {
		return "", errListen
	}
	return at.String(), nil
}
```

| 位置 | 改动 |
| --- | --- |
| `http.go:48` `NewHTTP(svc)` | 签名不变，内部传 `localAddress(...)`。约 10 个测试文件在用它 |
| `http.go:53` `newHTTP` | 改成 `newHTTP(svc *service.Platform, addr string, filters ...http.FilterFunc)` |
| `per_vault.go:37` `PersonnelServer` | 签名不变。先取地址，出错就返回。这是正式启动的唯一入口（`cmd/server/wire_gen.go:46`） |

**为什么这样最小。** 不动 Wire，不动旧变量，不改测试用的入口。只收一个完整的「IP:端口」，不收主机名，少一种写错的可能。

**先写的测试**（`internal/server/listen_test.go`，只测函数，不开端口）：

1. 什么都不设，得到 `127.0.0.1:7788`。
2. 只设 `PLAT_DIRECTORY_PORT=7820`，得到 `127.0.0.1:7820`；写错时仍是 7788。这是锁住旧行为。
3. `0.0.0.0:7788` 且有可信代理，通过；没有可信代理，报错。
4. `127.0.0.1:9000` 没有可信代理也通过。
5. `localhost:7788`、`:7788`、端口 0、带区域的 IPv6、多余空格，全部报错。
6. 非目录模式下设了这个变量，报错。旧模式没有账套隔离，不应对外。

**风险。** 设成 `0.0.0.0` 后，同一容器网络里的其他容器都能连到后端。网络隔离由部署负责：后端不开宿主机端口，不进网关网络。

## C2 连接部署库

**现状。** `internal/localdb/local.go:35-44` 的 `validTarget` 只认 `127.0.0.1` 和 `plat_test`、`plat_dev` 两个库名。47 到 56 行的 `Open` 再收窄到 `plat_dev`。`server` 和 `provision` 两个程序的所有命令都走 `Open`。`local_test.go:14-23` 锁着拒绝规则。

**改法。** `validTarget` 和 `OpenTest` 一个字不改，测试仍然不可能碰到部署库。只在 `Open` 前面多一条明确登记过的路：

```go
// target 是通过核对的连接目标。
type target struct {
	url  *url.URL // 连接地址
	mark string   // 库内必须存在的环境标记，本机开发库为空
}

// openTarget 没有登记部署库时沿用本机规则；登记后必须完全相同并带环境标记。
func openTarget(raw string, env func(string) string) (target, error)

// deployedTarget 核对主机、端口和库名与登记值逐字相同。
func deployedTarget(u *url.URL, allow string) bool

func connect(ctx context.Context, u *url.URL, mark string) (*Database, error)
func configurePool(ctx context.Context, db *sql.DB, path, mark string) error
```

规则：

| 情况 | 结果 |
| --- | --- |
| 两个新变量都没设 | 和现在一样，只认本机 `plat_dev` |
| 只设了一个 | 拒绝 |
| `PLAT_DSN` 的主机、端口、库名和 `PLAT_DB_TARGET` 有一处不同 | 拒绝 |
| DSN 没写端口，或登记的库名是 `plat_test`、`plat_dev` | 拒绝 |
| 连接参数不是空也不是 `sslmode=disable` | 拒绝，和现在一样 |
| 连上后，库里的标记与 `PLAT_DB_MARK` 不同 | 断开并拒绝 |

标记写在数据库一侧，由数据库管理员设一次：

```sql
ALTER DATABASE hrm_trial SET plat.mark = 'trial';
```

`configurePool` 第 78 行的查询加一列 `coalesce(current_setting('plat.mark', true), '')`，和库名一起核对。`connect` 现有三处调用在 55、103、128 行，后两处是测试，传空串。

**为什么这样最小。** 保留了原来「连接前查、连接后再查」两道检查，只是多了一条登记的目标。库名标记能挡住一种真实的错误：试用站的配置里误填了正式库的地址。

**先写的测试：**

1. `local_test.go` 原有用例全部保留并通过。
2. 上表每一行一条，只测 `openTarget`，不连库。
3. 设了部署目标后，`OpenTest` 对部署地址仍然拒绝。
4. 用本机 `plat_test` 测标记：标记相同能连，不同、没有标记都拒绝，且错误里没有 DSN 和口令。
5. `provision` 的 `prepare`、`apply` 用同一规则。

**风险。**

- 库和后端之间是明文连接。只适用于同一台机器上、只有后端和数据库的内部网络。数据库放到别的机器时，要另做证书校验，不能直接放开。
- `plat.mark` 是自定义设置，按 PostgreSQL 的一般规则要用超级用户设置。没有实测。

## C3 企业名称

**不用改代码。** `internal/localdb/account.go:67` 确实写死「本地验收企业」，但只有 `init-local` 走这里。仓库已经有更合适的入口 `cmd/provision`：

| 命令 | 做什么 |
| --- | --- |
| `provision prepare` | 装表结构，要许可 |
| `provision review` | 读申请，算出摘要，给第二个人核对，不连库 |
| `provision apply` | 核对摘要后，一次建好企业、根组织、四个预设角色、管理员、首个账套和授权 |

企业名称、账套名称、时区、管理员姓名都在申请里填。同一申请号重复提交不会建两次。

**约定：部署库只用 `provision`，不用 `init-local`。** `provision/existing_test.go:47` 依赖这几个写死的字，改了反而会破坏旧测试。

**风险。** 有人在部署库误跑 `init-local`，会建出「本地验收企业」。C2 完成后，可以顺手让 `init-local` 在设了 `PLAT_DB_TARGET` 时直接拒绝，改一行，加一条测试（`cmd/server/bootstrap.go:41`）。建议一起做。

## C4 真实来源地址

**现状。** 后端没有任何地方读来源地址。放到网关后面，所有请求看起来都来自代理容器。

**改法。** 新包 `internal/clientip`：

```go
// Parse 读取逗号分隔的网段。空值返回空列表；拒绝 0.0.0.0/0 和 ::/0。
func Parse(raw string) ([]netip.Prefix, error)

// Resolve 只在直接来访者可信时才读 X-Forwarded-For。
// 从右往左跳过可信地址，返回第一个不可信的地址。
func Resolve(r *http.Request, trusted []netip.Prefix) (netip.Addr, bool)

func With(ctx context.Context, a netip.Addr) context.Context
func From(ctx context.Context) (netip.Addr, bool)
```

`PersonnelServer` 里加一层过滤器，写法照 `per_vault.go:52` 已有的那个。

**不能只取最后一个地址。** 部署草稿里有两层代理：网关，再到本站的静态页容器。两层都是 Caddy 时，最后一个地址很可能是网关自己。那样全公司会被算成同一个人，登录限制会误伤所有人。从右往左跳过可信地址，一层和两层都对。飞书设计附录里「取网关写入的最后一跳」要按这条改。

**先写的测试：**

1. 直接来访者不可信，带了 `X-Forwarded-For`，仍返回直接来访者。
2. 一层代理、两层代理都取到真实地址。
3. 来访者自己在最左边伪造一个地址，不被采用。
4. 头里有乱码、空值、多个同名头、IPv6、`::ffff:` 开头的地址。
5. 所有地址都可信时，返回最左边那个，不报错。
6. `0.0.0.0/0` 被拒绝。

**风险。** 网段填大了，同网段的其他容器就能伪造来源。只填两个代理的地址。容器地址要固定，否则重建后限制会失准。来源地址属于个人信息，不写进日志。

## C5 健康检查

**现状。** 没有。部署草稿的 `APP_HEALTH_PATH` 在等这里定。

**改法。** 新文件 `internal/server/health.go`，在 `cmd/server/main.go:151` 的 `serveHTTP` 里、`Run` 之前注册：

```go
// RegisterHealth 注册存活和就绪两个检查，不返回版本、库名或错误原文。
func RegisterHealth(s *khttp.Server, ready func(context.Context) error)

// Ready 确认数据库可用，由 localdb 提供。
func (d *Database) Ready(ctx context.Context) error
```

| 路径 | 检查什么 | 返回 |
| --- | --- | --- |
| `/healthz` | 进程能应答 | 200 `ok` |
| `/readyz` | 2 秒内能连到数据库 | 200 `ok`，否则 503 `unavailable` |

`http.go:166` 的 `limit` 对这两个路径不写日志，不然每 15 秒一行。**部署用 `/readyz`。** 两个路径只给容器内部用，网关和静态页容器都不转发。

**为什么这样最小。** 不进 Protobuf，不进 OpenAPI，不动 Wire，不算对外接口。

**先写的测试：** 库正常时两个都是 200；库断开时 `/healthz` 仍是 200、`/readyz` 是 503；正文里没有错误原文；检查超过 2 秒会返回而不是挂住；`POST` 被拒绝；不带令牌也能访问，但其他接口仍要令牌。

**风险。** 库短暂断开时 `/readyz` 会失败。编排不要因为它失败就立刻重启，重启会让所有人重新登录。

## C6 登录次数限制

**现状。** 免登录的三个接口都没有次数限制：

| 接口 | 位置 |
| --- | --- |
| `POST /admin/v1/login` | `internal/service/platform.go:129` |
| `POST /admin/v1/refresh-token` | `internal/service/platform.go:137` |
| `POST /admin/v1/personnel-activation/consume` | `internal/service/per_activation_http.go:235` |

账号的 `LockedUntil` 只有读取（`internal/identity/account.go:152`），没有代码写入。口令用 BCrypt，每次校验都耗 CPU，不限次数还能把服务拖慢。别的地方有限制：登录名查询、导出、工资预览，都不覆盖登录。

**改法。** 新包 `internal/ratelimit`，只做计数：

```go
// Rule 一条限制。
type Rule struct {
	Limit  int32         // 窗口内允许的次数
	Window time.Duration // 窗口长度
}

func New(r Rule, now func() time.Time) *Limiter
func (l *Limiter) Take(key string) (wait time.Duration, ok bool) // 先占一次
func (l *Limiter) Refund(key string)                            // 登录成功后退回
```

计数放在固定 65,536 格的数组里，按随机种子的哈希落格。内存不会随攻击增长，每条规则约 1 MB。两个名字偶尔落进同一格，只会多算几次，不会放过。

新文件 `internal/service/login_gate.go` 组合规则，在 `NewPlatform`（`platform.go:50`）里建，签名不变。没有建时拒绝登录，不放行。

| 规则 | 次数 | 说明 |
| --- | --- | --- |
| 账号加来源 | 15 分钟 10 次失败 | 挡住对一个人反复试口令 |
| 账号合计 | 15 分钟 50 次失败 | 挡住换地址试同一个人 |
| 来源合计 | 每分钟 300 次 | 登录、续期、激活合计。同一办公室共用出口，要放宽 |
| 激活票据号 | 15 分钟 10 次失败 | |

做法：先占一次，再校验口令。登录成功，或者是数据库故障这类不是口令错的情况，退回账号的那一次。这样并发猜测也算得准，数据库抖动也不会把人锁住。超限时返回：

```go
kerr.New(429, "LOGIN_TOO_FREQUENT", "登录太频繁，请稍后再试")
```

并写 `Retry-After`。登录页本来就显示后端给的文字，前端不用改。激活接口用现成的 `errPERBusy`（429 `PER_BUSY`，`personnel_errors.go:161`）。现有的 `personnelRetryAfter` 最多只写 60 秒，不能直接用，要另写一个。

**和其他设计的关系。** 飞书设计 F2 和接入设计 W4 说的是同一件事。**建议把 C6 单独做一次，放在 F2 之前**，飞书登录和个人令牌只调用它。F2 写的是「同一账号 15 分钟 10 次」，这里拆成两条，是为了不让别人用 10 次错误口令就把你挡在外面。

**先写的测试：**

1. 连错 10 次，第 11 次即使口令正确也返回 429，并有 `Retry-After`。
2. 时间到了恢复。时间用传入的 `now`，不等真实时间。
3. 换来源地址后，本人仍能登录；合计到 50 次才挡。
4. 正常登录 100 次不受影响。
5. 100 个并发错误口令，真正校验口令的不超过 10 次。
6. 账号存在和不存在，超限时的返回完全一样。
7. 数据库故障不计入失败。
8. 大量随机账号名，内存不增长。
9. 取不到来源地址时，账号规则仍生效。

**风险。**

- 计数在内存里，重启清零。只有一个实例，可以接受。
- 有人故意刷满 50 次，能让一个账号最多 15 分钟登不上。飞书登录不算在内，可以照常用。
- 账号不存在时，现在不做 BCrypt 就返回（`identity/account.go:83-88`），回应更快，能据此猜账号是否存在。这不属于本项，另记一条。

## C7 停机收尾

**已写好（2027-01-01），在 `codex/hrm-stop-tidy`。** 下面是原来的设计，和实际的差异见[任务 0020 第 5 节](../tasks/0020-203216-task.md)。

**现状。** `main.go:153` 直接 `kratos.New(...).Run()`，没有设停机时限。六个后台任务会先取消再等待。但导出和导入的生成任务没有人等（`directory/personnel_export_worker.go:54`、`personnel_import_worker.go:53`），进程会直接退出。

**不会丢单。** 任务状态在数据库里，租约 2 分钟。用户再查进度时会重新开始。所以这项是建议，不是必须。旧版导出接口是例外，停机后要重新提交，现在没有页面用它。

**改法：**

```go
// personnel_job_log.go
var personnelJobs sync.WaitGroup // 正在生成的导出和导入

// WaitPersonnelJobs 等待在办任务，到时限就返回，不强行中断。
func WaitPersonnelJobs(ctx context.Context) error
```

两处 `go` 改成 `personnelJobs.Go(...)`（Go 1.25 自带）。`serveHTTP` 加 `kratos.StopTimeout(12 * time.Second)`，`Run` 返回后最多再等 10 秒。12 秒是因为单个请求最长 10 秒。

**先写的测试：** 有在办任务时会等；超过时限会返回；没有任务时立刻返回；停机后再查进度，任务能重新办完。

**风险。** 容器的停止等待要比这长。**建议 45 秒**，部署草稿已经是 45 秒。Kratos 收到停止信号后的行为已核对过源码，并用真实程序试过。

## C8 启动失败说清原因

**已写好（2027-01-01），在 `codex/hrm-stop-tidy`。** 下面是原来的设计，和实际的差异见[任务 0020 第 5 节](../tasks/0020-203216-task.md)。

**现状。** `main.go:20-24` 只打印错误的类型，例如 `*errors.errorString`。这样不泄露连接串，但部署时看不出是地址错、库错还是密钥错。

**改法。** 各步骤的错误包一层固定代号，日志写成 `PLAT_START_FAILED stage=DB_MARK`。代号只有这些：`CONFIG`、`LISTEN`、`DB_TARGET`、`DB_CONNECT`、`DB_MARK`、`DB_POOL`、`MODE`、`SERVER`。实际又加了 `COMMAND`、`DB_SEED`、`PROXY`。不打印错误原文。

**先写的测试：** 每个代号一条；含口令的 DSN 出错时，输出里搜不到口令、主机和库名。

## C9 建库许可工具

**已写好（2027-01-01），在 `codex/hrm-permit-tool`。** 下面是原来的设计，和实际的差异见[任务 0017 第 5 节](../tasks/0017-203216-task.md)。

**现状。** 部署库每次装结构都要一份签名许可（`internal/localdb/local.go:153`、`internal/data/migrations/per_gate.go`）。**仓库里没有签发工具**，只有测试里的写法（`internal/localdb/per_prepare_test.go` 的 `rehearsePER`、`signPERPermit`）。相关代码在 `internal` 下，所以工具只能写在这个仓库里。

许可签的是什么、要几份，见 [overview.md 第 5 节](overview.md#db)。

**改法。** 新命令 `cmd/permit`，三个子命令，把连库和私钥分开：

| 子命令 | 在哪运行 | 做什么 |
| --- | --- | --- |
| `inventory` | 部署机 | 只读目标库，输出库名、模式、安装身份和当前结构 |
| `rehearse` | 隔离的演练库 | 在临时模式里真装一遍，输出两个阶段的结构指纹 |
| `sign` | 保管私钥的电脑 | 不连库。读清单和私钥文件，显示要签的内容，输出许可 |

```go
func inventory(ctx context.Context, db *localdb.Database) (manifest, error)
func rehearse(ctx context.Context, dsn string) (created, installed string, err error)
func sign(p migrations.PERPermit, key ed25519.PrivateKey) (string, error)
```

`rehearse` 走 `OpenTest`，所以只能在本机 `plat_test` 上跑，碰不到部署库。有效期最长 1 小时。私钥文件权限必须是 600，不接受环境变量，不打印。

**先写的测试：** 签出的许可能被 `ReadPERPermit` 接受；改一个字节就拒绝；过期拒绝；从空模式走完 `inventory`、`rehearse`、`sign`、`prepare` 两个阶段，最后是 `0011`；换一个库名后同一份许可被拒绝。

**风险。** 私钥一旦放到服务器上，这道检查就没有意义了。签发人和执行人应是两个人。

## C10 图标打进页面包

**已做（2027-01-01），在 `codex/hrm-unified-style`，未提交。** 位置改为更底层的 `packages/@core/base/icons/src/local`，共 39 个图标，约 12 KB。没有打包的图标显示为空，不再去网上取。单测 2 条和浏览器 SMK-16 先失败后通过。以后增加菜单图标时，缺图标的单测会失败并列出名字。

**现状。** 菜单图标是 `lucide:*` 这样的名字，页面运行时去公开的图标服务取图。已在浏览器里证实，每次打开会连三个外部地址，只带图标名，没有人事内容。后果有两个：浏览器会访问第三方；严格的安全头会把它挡住，菜单图标变空。

**改法。** 构建时把用到的图标集登记到本地。只收用到的图标，不要整套打进去。位置在前端 `src/frontend/admin/vue-vben/packages/icons`。

**先写的测试：** 菜单里出现的每个图标名都能在本地找到；浏览器验收时，没有任何请求发往本站以外的地址。

---

## 不建议现在做的

| 想法 | 为什么不做 |
| --- | --- |
| 会话存进数据库或 Redis，支持多实例 | 改动大。现在的人数一个实例够用 |
| 后端自己处理 HTTPS | 证书由网关管 |
| 后端托管静态页 | 静态页容器更简单，缓存也好控制 |
| 换掉 10 秒时限 | 办理仍限 10 秒。后端收完正文才开始计时，收正文另有时限，见[任务 0030](../tasks/0030-203216-task.md) |
| 给后端一个不能改表结构的数据库账号 | 会改变结构指纹，以后升级会被拒绝。见 overview 第 5 节 |

## 不改代码能不能先跑

理论上可以：数据库、后端和一个小代理放进同一个网络空间，都走 `127.0.0.1`，库名用 `plat_dev`。只适合看虚构数据，不能当正式站，因为没有登录次数限制。没有试过。
