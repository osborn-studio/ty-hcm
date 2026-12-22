// 核准资料必须属于同一开通结果，不允许正确的批准在其他企业或其他账号使用。
package main

import (
	"crypto/rand"
	"fmt"
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/provision"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// TestRecoverRegisteredTenants 两家企业的首管均已自然到期，甲的批准不能跨企业或跨账套。
func TestRecoverRegisteredTenants(t *testing.T) {
	f, _ := registeredCase(t)
	now := time.Now().UTC()
	second, err := provision.Apply(f.ctx, f.db.Client, provision.Input{CustomerKey: "other", Name: "独立乙企业", Kind: "GROUP",
		TimeZone: "UTC", BookCode: "second", BookName: "乙账套", Username: "second_owner", AdminName: "乙管理员", Password: rand.Text(),
		PersonKey: rand.Text(), From: now.Add(-time.Hour), Until: now.Add(time.Hour), RequestKey: rand.Text(), Operator: "reviewer", Evidence: rand.Text()})
	if err != nil {
		t.Fatal(err)
	}
	f.expire(true)
	// 先尝试错用账套，再尝试将整份核准交换给另一家企业。
	t.Setenv("PLAT_RECOVERY_BOOK_ID", fmt.Sprint(second.InitialBookID))
	f.rejectForeign(t)
	t.Setenv("PLAT_RECOVERY_TENANT_ID", fmt.Sprint(second.TenantID))
	t.Setenv("PLAT_RECOVERY_USER_ID", fmt.Sprint(second.AdminUserID))
	f.rejectForeign(t)
}

// rejectForeign 原授权及已开通事件均须保留，禁止任何新受理。
func (f *recoveryCase) rejectForeign(t *testing.T) {
	t.Helper()
	db := f.db.Client
	if recoverAdmin(f.ctx, f.db) == nil || db.HcmCommand.Query().ExistX(f.ctx) || db.HcmAssignment.Query().CountX(f.ctx) != 2 ||
		db.HcmEvent.Query().CountX(f.ctx) != 2 || db.HcmGrant.Query().CountX(f.ctx) != 2 {
		t.Fatal("跨企业恢复被受理或写入了额外授权")
	}
}

// TestRecoverRegisteredCandidate 同企业的另一个无绑定账号即使在登记目录中也不能冒用原首管的开通结果。
func TestRecoverRegisteredCandidate(t *testing.T) {
	f, grant := registeredCase(t)
	f.expire(true)
	f.username, f.secret = rand.Text(), rand.Text()
	f.createCandidate(t)
	// 给同企业普通账号构造齐备的登记与核准件，保留原开通摘要以验证实际归属。
	t.Setenv("PLAT_RECOVERY_USER_ID", fmt.Sprint(f.uid))
	grant["userId"] = f.uid
	grant["memberId"] = f.db.Client.Membership.Query().Where(membership.UserID(f.uid)).OnlyIDX(f.ctx)
	recoveryFile(t, recoveryApprovalFile, grant)
	recoveryFile(t, "PLAT_SCOPE_CATALOG_FILE", []scopecatalog.Catalog{{TenantID: uint32(f.book.TenantID), BookID: fmt.Sprint(f.book.ID),
		Version: "certified-v1", Managers: []scopecatalog.Manager{{UserID: f.uid, PersonKey: os.Getenv("PLAT_RECOVERY_PERSON_KEY")}}}})
	f.mustReject(t)
}

// TestRecoverRegisteredChanged 账号失效代次、原审批事件或独立登记变化都要阻断已核准请求。
func TestRecoverRegisteredChanged(t *testing.T) {
	f, _ := registeredCase(t)
	f.expire(true)
	t.Run("登记移除", func(t *testing.T) {
		recoveryFile(t, "PLAT_SCOPE_CATALOG_FILE", []scopecatalog.Catalog{})
		f.mustReject(t)
	})
	// 原开通事件与新批准相互独立，原证据错误时禁止接管。
	f.db.Client.HcmEvent.Update().SetDetails([]byte("{}")).ExecX(f.ctx)
	f.mustReject(t)
}

// TestRecoverRegisteredExpiredEpoch 已出具的批准不随账号代次改变自动更新。
func TestRecoverRegisteredExpiredEpoch(t *testing.T) {
	f, _ := registeredCase(t)
	f.expire(true)
	f.db.Client.HcmAccountEpoch.UpdateOneID(int64(f.uid)).AddVersion(1).ExecX(f.ctx)
	f.mustReject(t)
}
