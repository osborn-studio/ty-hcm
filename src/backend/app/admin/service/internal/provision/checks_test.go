// 存量企业中明确指出待核环节，校验既有首管确有可用的登录身份。
package provision

import (
	"crypto/rand"
	"errors"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/identity"
)

// TestAdminCredential 仅有授权分配却无法登录时不能将补根标为已开通。
func TestAdminCredential(t *testing.T) {
	ctx, db := isolated(t)
	in := previous(t, ctx, db)
	db.UserCredential.Update().SetStatus("DISABLED").ExecX(ctx)
	blocked(t, ctx, db, in)
	// 修复由原维护路径完成，开通命令不能自行恢复账号。
	if db.UserCredential.Query().OnlyX(ctx).Status.String() != "DISABLED" {
		t.Fatal("补根自动恢复了原账号")
	}
	db.UserCredential.Update().SetStatus("ENABLED").ExecX(ctx)
	_, err := Apply(ctx, db, in)
	must(t, err)
}

// TestReviewCategory 仅展示待复核的环节，不输出人员或企业标识。
func TestReviewCategory(t *testing.T) {
	ctx, db := isolated(t)
	in := previous(t, ctx, db)
	in.RootOrgID = makeRoot(ctx, db, in, "approved")
	makeRoot(ctx, db, in, "dual")
	_, err := Apply(ctx, db, in)
	if !errors.Is(err, ErrReview) || !strings.Contains(err.Error(), "组织") || strings.Contains(err.Error(), in.Name) {
		t.Fatal("申请人无法辨认组织待核环节或回执包含敏感资料")
	}
}

// TestNoTakeover 原号查询不能换凭据或用改写后的核准内容覆盖原企业。
func TestNoTakeover(t *testing.T) {
	ctx, db := isolated(t)
	in := approved()
	r, err := Apply(ctx, db, in)
	must(t, err)
	next := in
	next.Password = rand.Text()
	same, err := Apply(ctx, db, next)
	if err != nil || same != r {
		t.Fatal("原申请重查没有保留原回执")
	}
	next.Operator = "another"
	if _, err = Apply(ctx, db, next); !errors.Is(err, ErrReview) || db.HcmProvision.Query().CountX(ctx) != 1 {
		t.Fatal("同一核准编号换资料后重复开通")
	}
	verifyLogin(t, identity.New(db, loginKey), in, r)
}
