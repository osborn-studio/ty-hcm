# 「我的资料」接口接通步骤（任务卡 0003）

读取、会话核对、菜单判断、日志登记和协议文件已经在分支 `codex/hrm-w1-profile` 里。
**状态：第 1 到 6 步和第 8 步已在 2027-01-01 做完。** 用真实生成代码跑过，结果见[任务卡 0003](../tasks/0003-203216-task.md)。

本文列出生成代码之后还要加入的内容。路径都相对 `src/backend/app/admin/service/internal/`，另有说明的除外。

实际做法有两处不同：没有用 `pwsh`，直接运行脚本里的三条 `buf` 命令；另外改了页面守卫和登录首页，见[清单](../tasks/task-list.md)。

## 1. 生成代码

协议文件：

- `src/backend/api/protos/hcm/service/v1/personnel_my_profile.proto`
- `src/backend/api/protos/admin/service/v1/i_personnel_my_profile.proto`

在 `src/backend` 下运行 `make api openapi ts`。它会调用 `pwsh` 和 `buf`，需要先得到用户批准。

## 2. 新增 `service/per_my_profile.go`

```go
// 本人资料接口：只按当前登录会话读取，逐项写出约定字段。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
)

// profileServed 标记接口已随本次构建发布，「我的资料」菜单由此打开。
func (s *Platform) profileServed() {}

// ReadMyProfile 请求带任何参数或正文都拒绝，避免调用方以为可以指定他人。
func (s *Platform) ReadMyProfile(ctx context.Context, _ *api.Empty) (*api.MyProfileReply, error) {
	return draftResult(personnelAction(ctx, func(ctx context.Context) (*api.MyProfileReply, error) {
		if !emptyPersonnelRequest(ctx) {
			return nil, roles.ErrInvalid
		}
		row, err := directory.ReadMyProfile(ctx, s.auth, token(ctx))
		if err != nil {
			return nil, err
		}
		return projectMyProfile(row), nil
	}))
}

// projectMyProfile 逐项写出白名单字段，读取结果新增字段时不会自动外露。
func projectMyProfile(row directory.MyProfile) *api.MyProfileReply {
	out := &api.MyProfileReply{Linked: row.Linked, Name: row.Name}
	for _, job := range row.Jobs {
		out.Jobs = append(out.Jobs, &api.MyProfileJob{
			Company: job.Company, StaffNo: job.StaffNo, Department: job.Department,
			Store: job.Store, Position: job.Position, Supervisor: job.Supervisor,
			Relation: job.Relation, Status: job.Status, HiredOn: job.HiredOn,
		})
	}
	return out
}
```

必须保留 `emptyPersonnelRequest` 这一步：框架绑定地址参数时会忽略不认识的字段，不检查就会对 `?userId=1` 返回 200。

## 3. 注册路由 `server/http.go`

在 `registerEntryServices` 里，紧接 `RegisterPersonnelEntryHTTPServer` 之后加一行：

```go
	admin.RegisterPersonnelMyProfileHTTPServer(s, svc)
```

不要放在 `if svc.Database != nil` 那一段。菜单开关按选账模式 `BooksEnabled()` 判断，注册条件必须与它相同，否则会出现点开是 404 的菜单。
独立目录模式继续由 `directoryOnly` 返回 404，不用改。

## 4. 日志动作改用生成常量

`server/per_safe_log.go` 里把 `"ReadMyProfile"` 换成：

```go
path.Base(admin.OperationPersonnelMyProfileReadMyProfile)
```

`perlog/allowlist.go` 已登记这个动作，不用再改。

## 5. 菜单怎样打开

菜单同时满足两个条件才出现：

1. `*Platform` 带有 `profileServed()` 方法，也就是第 2 步的文件已经加入。
2. 服务运行在选账模式。

没有单独的环境变量。前端页面 `/app/my-profile/index` 要和第 2 步一起发布；如果接口先上线、页面后上线，先不要加 `profileServed()` 这一行，其余代码可以照常加入。

加入标记后，`service/per_page_profile_0003_test.go` 的 `TestPERSelf0003MenuGate` 第一条断言会失败，这是有意锁住的，要改成：

```go
	require.True(t, profileMenuOpen(&Platform{}, true))
```

显示规则：普通会话总是显示；入职专用会话只有已有在职工作时显示，待入职时只有「我的入职」。

## 6. 随接口加入的测试

T12 和 HTTP 状态码，新增 `server/per_my_profile_http_0003_test.go`：

```go
// 本人资料的真实 HTTP 入口：只认会话，任何指定他人的参数都按参数错误拒绝。
package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// profileBody0003 发送带正文的读取请求，返回状态码。
func profileBody0003(f *fixture, body string) int {
	r := httptest.NewRequest(http.MethodGet, "/admin/v1/hcm/my-profile", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+f.token)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, r)
	return out.Code
}

// TestPERSelf0003HTTP 普通会话可读，多传编号、工号、姓名或公司一律 400，未登录 401。
func TestPERSelf0003HTTP(t *testing.T) {
	f, _ := entryAccount24(t, false)
	const path = "hcm/my-profile"
	require.Equal(t, false, f.call(t, path, nil, 200)["linked"])
	// 参数放在地址或正文里都不能生效。
	for _, extra := range []string{"?userId=1", "?personId=1", "?staffNo=NO1", "?name=synthetic", "?companyId=1"} {
		f.call(t, path+extra, nil, 400)
	}
	require.Equal(t, 400, profileBody0003(f, `{"userId":1}`))
	require.Contains(t, pageRoutes1(entryRoot(t, f, "3")), "MyProfile")
	f.token = ""
	f.call(t, path, nil, 401)
}

// TestPERSelf0003HTTPEntry 待入职的专用账号读取被拒绝，菜单也只有我的入职。
func TestPERSelf0003HTTPEntry(t *testing.T) {
	f, _ := entryAccount24(t, true)
	f.call(t, "hcm/my-profile", nil, 403)
	require.Equal(t, map[string]string{"MyEntry": "EntryHome"}, pageRoutes1(entryRoot(t, f, "3")))
}
```

逐项写出，新增 `service/per_my_profile_0003_test.go`：

```go
// 对外返回逐项来自读取结果，字段集合与约定一致。
package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// TestPERSelf0003Project 每一项写到同名字段，不串位也不遗漏。
func TestPERSelf0003Project(t *testing.T) {
	job := directory.MyProfileJob{Company: "1", StaffNo: "2", Department: "3", Store: "4", Position: "5",
		Supervisor: "6", Relation: "7", Status: "8", HiredOn: "9"}
	got := projectMyProfile(directory.MyProfile{Linked: true, Name: "0", Jobs: []directory.MyProfileJob{job}})
	require.True(t, got.Linked)
	require.Equal(t, "0", got.Name)
	require.Len(t, got.Jobs, 1)
	want := &api.MyProfileJob{Company: "1", StaffNo: "2", Department: "3", Store: "4", Position: "5",
		Supervisor: "6", Relation: "7", Status: "8", HiredOn: "9"}
	require.Equal(t, want, got.Jobs[0])
}
```

协议字段白名单，生成后加在同一个文件里（这一段没有跑过，需要引入 `google.golang.org/protobuf/reflect/protoreflect`）：

```go
// TestPERSelf0003Proto 协议字段与约定逐一相等，多一个字段就不通过。
func TestPERSelf0003Proto(t *testing.T) {
	names := func(m protoreflect.MessageDescriptor) []string {
		var out []string
		for i := range m.Fields().Len() {
			out = append(out, m.Fields().Get(i).JSONName())
		}
		return out
	}
	require.Equal(t, []string{"linked", "name", "jobs"}, names((&api.MyProfileReply{}).ProtoReflect().Descriptor()))
	require.Equal(t, []string{"company", "staffNo", "department", "store", "position", "supervisor", "relation", "status", "hiredOn"},
		names((&api.MyProfileJob{}).ProtoReflect().Descriptor()))
}
```

`server/per_case_0066_test.go` 的 `added66` 只接受 POST。本接口是 GET，不能直接加进 `actions66`；要么放宽这一处的方法判断，要么只靠上面的 HTTP 测试覆盖。

## 7. 返回约定

| 情况 | 状态码 | 内容 |
| --- | --- | --- |
| 有档案、有在职工作 | 200 | `linked=true`，每份工作一组 |
| 有档案、没有在职工作（普通会话） | 200 | `linked=true`，`jobs` 为空 |
| 没有关联档案，或归并关系核不清 | 200 | `linked=false`；核不清时后台另记企业和绑定编号 |
| 多传了参数或正文 | 400 | 参数错误 |
| 未登录、已退出、已轮换 | 401 | |
| 入职专用会话且没有在职工作 | 403 | |
| 数据库出错 | 503 | 沿用人事接口的现有写法 |

## 8. 要同步的文档

- `docs/endpoints/modules/PER-entry-contract.md`：加 `GET /admin/v1/hcm/my-profile` 一行和两个返回消息。
- `docs/endpoints/modules/PER-api-and-sequence.md`：加本人读取的调用顺序。
- `src/backend/api/openapi/openapi.yaml` 和前端生成客户端由第 1 步更新，不手改。
