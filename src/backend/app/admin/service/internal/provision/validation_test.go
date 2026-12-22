// 输入完整性、核准来源与授权末段失败后的真实数据库回滚。
package provision

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/identity"
)

// TestNoAuthority 申请必须有稳定核准依据、管理身份和当前有效期限。
func TestNoAuthority(t *testing.T) {
	ctx, db := isolated(t)
	in := approved()
	in.Evidence = "   "
	if _, err := Apply(ctx, db, in); !errors.Is(err, ErrInvalid) {
		t.Fatal("开通未拒绝空白核准依据")
	}
	in = approved()
	in.PersonKey = ""
	if _, err := Apply(ctx, db, in); !errors.Is(err, ErrInvalid) {
		t.Fatal("缺少首管身份核准")
	}
	in = approved()
	in.Until = time.Now().UTC().Add(-time.Minute)
	if _, err := Apply(ctx, db, in); !errors.Is(err, ErrInvalid) || db.Tenant.Query().CountX(ctx) != 0 {
		t.Fatal("管理范围已失效仍然开通")
	}
}

// TestRetryRollback 目录在末段拒绝写入后不能留下账号、角色或半套业务，原申请可续办。
func TestRetryRollback(t *testing.T) {
	ctx, db := isolated(t)
	in := approved()
	perm := db.Permission.Create().SetName("核准待启用").SetCode("hcm:platform:manage").SetStatus("OFF").SaveX(ctx)
	if _, err := Apply(ctx, db, in); !errors.Is(err, ErrReview) {
		t.Fatal("目录冲突未转待核")
	}
	if db.Tenant.Query().CountX(ctx)+db.Role.Query().CountX(ctx)+db.User.Query().CountX(ctx)+db.OrgUnit.Query().CountX(ctx)+
		db.HcmBook.Query().CountX(ctx)+db.HcmProvision.Query().CountX(ctx)+db.HcmBookOrg.Query().CountX(ctx) != 0 {
		t.Fatal("开通失败出现半套已开放范围")
	}
	db.Permission.UpdateOneID(perm.ID).SetStatus("ON").ExecX(ctx)
	r, err := Apply(ctx, db, in)
	if err != nil || db.HcmPersonBinding.Query().CountX(ctx) != 0 || db.HcmGrant.Query().OnlyX(ctx).ResourceCode != "hcm.platform" {
		t.Fatalf("首管应当无需员工身份且只有平台管理范围 %v", err)
	}
	verifyLogin(t, identity.New(db, loginKey), in, r)
}

// loginKey 使用合成的单次登录传输配置。
var loginKey = rand.Text()[:16]

// verifyLogin 通过平台真实登录与会话重读核对首管资格。
func verifyLogin(t *testing.T, m *identity.Manager, in Input, r Receipt) {
	t.Helper()
	key := []byte(loginKey)
	encoded, err := crypto.AesEncrypt([]byte(in.Password), key, key)
	if err != nil {
		t.Fatal("合成账号口令传输失败")
	}
	pair, err := m.Login(t.Context(), in.Username, base64.StdEncoding.EncodeToString(encoded))
	if err != nil {
		t.Fatal("已开通首管无法登录")
	}
	a, err := m.Resolve(t.Context(), pair.Access)
	if err != nil || !a.Admin || a.BookID != r.InitialBookID || int64(a.TenantID) != r.TenantID || int64(a.UserID) != r.AdminUserID {
		t.Fatal("已开通身份无法管理初始账套")
	}
}
