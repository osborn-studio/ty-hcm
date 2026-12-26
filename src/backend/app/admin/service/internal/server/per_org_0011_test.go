// 组织变更必须重查只有登记号的原单，不能等到建立正式人员后才保护门店。
package server_test

import (
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0011DocketOrg 预览后新增未建档原单，改隶、停用都须在确认时重新检查。
func TestPER0011DocketOrg(t *testing.T) {
	for _, action := range []string{"MOVE", "DISABLE"} {
		t.Run(action, func(t *testing.T) {
			x := orgScenario(t)
			id := x.open(t)
			owner := docketOwner(t, x)
			req := structuralRequest(t, x, id, action)
			target := int64(id.(float64))
			registerDocket(t, x, owner, orgDocket{store: target, state: "DRAFT"})
			// 不能仅让旧确认失效，新的预览也得识别未结束的工作。
			x.call(t, orgApply, req, 409)
			x.call(t, orgPreview, req, 409)
			if x.find(t, id, x.tomorrow)["pathName"] != "合成集团 / 品牌甲 / 测试门店" {
				t.Fatal("有未建档原单的门店被修改")
			}
		})
	}
}

// TestPER0011DocketTarget 原单在另一组织也须保护接收店，已作废的草稿不再阻塞。
func TestPER0011DocketTarget(t *testing.T) {
	x := orgScenario(t)
	id := x.open(t)
	owner := docketOwner(t, x)
	target := int64(id.(float64))
	source := x.commitChange(t, x.create("源门店", "A02")).(float64)
	registerDocket(t, x, owner, orgDocket{store: target, state: "VOID"})
	req := structuralRequest(t, x, id, "MOVE")
	registerDocket(t, x, owner, orgDocket{store: int64(source), other: &target, state: "DRAFT"})
	x.call(t, orgPreview, req, 409)
}

// docketOwner 原单经办使用独立绑定，不能修改正在预览组织的管理员身份。
func docketOwner(t *testing.T, x *orgFixture) orgDocketOwner {
	t.Helper()
	user := unassignedAccount(t, x.fixture)
	db, ctx := x.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.HcmPersonBinding.Query().Where(binding.UserID(int64(user)), binding.EndedAtIsNil()).OnlyIDX(ctx)
	member := db.Membership.Query().Where(membership.UserID(user)).OnlyIDX(ctx)
	return orgDocketOwner{binding: id, member: int64(member)}
}

// orgDocketOwner 当前原单的成员与同账号的真实绑定。
type orgDocketOwner struct {
	binding int64 // 登记经办绑定
	member  int64 // 登记经办成员
}

// orgDocket 只设置办理主体、原店和可能的接收店，不预建账号或人员。
type orgDocket struct {
	store int64  // 原店
	other *int64 // 受影响的接收店
	state string // 当前修订的审核状态
}

// registerDocket 按兼容期现有的原单、修订和登记号约束保存同企业样本。
func registerDocket(t *testing.T, x *orgFixture, owner orgDocketOwner, d orgDocket) {
	t.Helper()
	db, ctx := x.db.Client, viewer.NewSystemViewerContext(t.Context())
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	// 建立同一账套的原单与当前修订，尚不生成正式人员。
	key := "reg-" + d.state
	c := tx.HcmCase.Create().SetTenantID(1).SetBookID(1).SetObjectKey(key).SetBusinessCode("PER").SetCompanyKey("co1").SaveX(ctx)
	r := tx.HcmRevision.Create().SetTenantID(1).SetBookID(1).SetCaseID(c.ID).SetRevisionNo(c.CurrentNo).
		SetOwnerMemberID(owner.member).SetOwnerBindingID(owner.binding).SetFormKey("entry").SetFormVersion("1").
		SetSubjectKey(key).SetPayload([]byte("{}")).SetApprovalState(d.state).SaveX(ctx)
	// 单独保留受影响门店和接收门店以覆盖双向依赖。
	tx.HcmPerDocket.Create().SetTenantID(1).SetBookID(1).SetCaseID(c.ID).SetRootCaseID(c.ID).SetRevisionID(r.ID).
		SetKind("ENTRY").SetSubjectKey(key).SetCompanyKey(c.CompanyKey).SetOrgID(d.store).SetNillableOtherOrgID(d.other).
		SetOwnerMember(owner.member).SetOwnerBindingID(owner.binding).SetStage("INIT").SetFillMode("NONE").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest(strings.Repeat("a", 64)).SetForm([]byte("{}")).ExecX(ctx)
	ensure(t, tx.Commit())
}
