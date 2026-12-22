// 在真实 PostgreSQL 中验证目录开户的账套归属、幂等和原子性。
package server_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/pkg/entgo/viewer"
)

// bookAccountRequest 仅通过目录提交账号，不携带角色和账套授权。
func bookAccountRequest(t *testing.T, f *fixture) object {
	t.Helper()
	in := newAccountInput(t, f)
	data := object{"username": in["username"], "realname": in["realname"], "password": in["password"]}
	return object{"requestKey": in["requestKey"], "data": data}
}

// TestBookCreatedAccount 未分配成员仅可在实际开户账套继续关联身份。
func TestBookCreatedAccount(t *testing.T) {
	f := bookFixture(t)
	approvals := approvedOpening(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	brand := f.call(t, "books", bookPayload(approvals[0], "ACCOUNT-A"), 200)
	// 使用相同请求号重试，目录和账号归属均只记录一次。
	request := bookAccountRequest(t, f)
	row := f.call(t, "users", request, 200)
	if f.call(t, "users", request, 200)["id"] != row["id"] {
		t.Fatal("目录开户重试改变账号编号")
	}
	// 可回读业务详情，但开户不附赠业务权限。
	current := detail(t, f, row)
	if current["id"] != row["id"] || current["assignments"] != "0" || current["personKey"] != "" || current["boundAt"] != "" {
		t.Fatal("目录开户后业务详情不一致")
	}
	checkBookAccountEvidence(t, f, request, row)
	checkOtherBookHidden(t, f, brand, row)
}

// checkBookAccountEvidence 核准一次开户、一条事件且不复制凭据与人员资料。
func checkBookAccountEvidence(t *testing.T, f *fixture, request, row object) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	event := db.HcmEvent.Query().Where(hcmevent.EventCode("ACCOUNT_CREATE")).OnlyX(ctx)
	// 归属依据要使用账号真实主键和办理人当时的身份版本。
	if event.BookID == nil || *event.BookID != 1 || event.TenantID != 1 || event.ActorKey != "1/1/1" || event.Outcome != "COMPLETED" ||
		event.ObjectKey != fmt.Sprintf("account:%.0f", row["id"]) || event.TraceID == "" || event.NewVersion == nil || *event.NewVersion != 1 {
		t.Fatal("开户审计与实际企业、账套、账号或办理人不一致")
	}
	// 受限摘要不得包含凭据和人员资料。
	for _, value := range request["data"].(object) {
		if bytes.Contains(event.Details, []byte(value.(string))) {
			t.Fatal("开户摘要泄露用户资料")
		}
	}
}

// checkOtherBookHidden 切换至同企业另一已授权账套时，列表、计数和详情均不可见。
func checkOtherBookHidden(t *testing.T, f *fixture, brand, row object) {
	t.Helper()
	f.token = f.call(t, "books/select", object{"bookId": brand["id"]}, 200)["access_token"].(string)
	if f.call(t, listPath+"?query=new-member", nil, 200)["total"] != "0" {
		t.Fatal("其他账套可以检索新账号")
	}
	f.call(t, fmt.Sprintf("%s/%.0f", listPath, row["id"]), nil, 404)
}

// TestBookAccountAtomic 账套归属审计写入失败必须回滚整次开户，允许原号续办。
func TestBookAccountAtomic(t *testing.T) {
	f := bookFixture(t)
	bookOrgSample(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	request := bookAccountRequest(t, f)
	restore := blockOpeningAudit(f)
	f.call(t, "users", request, 503)
	assertClean(t, f)
	// 业务事件失败后目录回执也不得存在。
	if f.db.Client.DirectoryChange.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 0 {
		t.Fatal("审计失败后残留目录回执")
	}
	// 重试后只留下成功一次的记录。
	restore()
	row := f.call(t, "users", request, 200)
	checkBookAccountEvidence(t, f, request, row)
}

// blockOpeningAudit 仅阻断本次测试的归属证据写入，返回恢复函数。
func blockOpeningAudit(f *fixture) func() {
	fail := true
	f.db.Client.HcmEvent.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			// 在事件入库前模拟故障，确认外层事务回滚。
			if fail {
				return nil, errors.New("隔离库审计写入失败")
			}
			return next.Mutate(ctx, m)
		})
	})
	return func() { fail = false }
}

// TestBookAccountRetained 先开未授权账号再增开品牌，原账套仍能关联核准人员。
func TestBookAccountRetained(t *testing.T) {
	f := bookFixture(t)
	approvals := approvedOpening(t, f)
	catalog(t, f, "book-test")
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	row := f.call(t, "users", bookAccountRequest(t, f), 200)
	// 从唯一账套进入多账套模式后，新账号仍属于原开账范围。
	brand := f.call(t, "books", bookPayload(approvals[0], "ACCOUNT-A"), 200)
	in := actionInput(detail(t, f, row), "BIND")
	in["personKey"] = "m1"
	f.call(t, changePath, confirmInput(t, f, in), 200)
	// 人员关联本身不产生业务分配或跨账套授权。
	current := detail(t, f, row)
	if current["personKey"] != "m1" || current["assignments"] != "0" {
		t.Fatal("增开账套后人员关联或业务分配错误")
	}
	checkOtherBookHidden(t, f, brand, row)
}
