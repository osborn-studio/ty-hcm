// 换卡仅传整卡与照片版本，独立核实以前不写现值。
package service

import (
	"context"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"strings"
	"testing"
)

// cardFixture 模拟已核当前资料并锁定上传件的依赖。
type cardFixture struct {
	basis CardBasis    // 当前在用版和本次照片
	saved []CardChange // 冻结新申请
}

// LockCard 锁定的照片使用当前版本。
func (f *cardFixture) LockCard(context.Context, *ent.Tx, int64) (CardBasis, error) {
	return f.basis, nil
}

// SubmitCard 仅交双人独立核对，不改现值。
func (f *cardFixture) SubmitCard(_ context.Context, _ *ent.Tx, _ CardBasis, in CardChange) error {
	f.saved = append(f.saved, in)
	return nil
}

// sampleCard 合成前导零和照片版次。
func sampleCard() (*cardFixture, CardChange) {
	b := CardBasis{Scope: newProfileFixture("requestCard").scope, Name: "合成", Photo: 2, Edition: 3}
	return &cardFixture{basis: b}, CardChange{Bank: strings.Repeat("行", 60), Number: "0000 1234 5678", Holder: b.Name, Photo: 2, Edition: 3, Reason: "换卡"}
}

// TestPER0027Card 去空格保留前零，拒绝无照片、错版、他人和非法号码。
func TestPER0027Card(t *testing.T) {
	f, in := sampleCard()
	s := CardService{Repo: f}
	require.NoError(t, s.Submit(t.Context(), &ent.Tx{}, in))
	require.Equal(t, "000012345678", f.saved[0].Number)
	// 缺失任一必要项都不得进入待核。
	for _, edit := range []func(*CardChange){
		func(v *CardChange) { v.Holder = "他人" }, func(v *CardChange) { v.Bank += "行" }, func(v *CardChange) { v.Bank = " " },
		func(v *CardChange) { v.Photo = 0 }, func(v *CardChange) { v.Edition++ }, func(v *CardChange) { v.Number = "12345678901" },
		func(v *CardChange) { v.Number = strings.Repeat("0", 20) }, func(v *CardChange) { v.Number += "a" },
	} {
		bad := in
		edit(&bad)
		require.Error(t, s.Submit(t.Context(), &ent.Tx{}, bad))
	}
	f.basis.Pending = true
	require.Error(t, s.Submit(t.Context(), &ent.Tx{}, in))
	require.Len(t, f.saved, 1)
}

// goodReview 由另一位全范围 HR 对应本版照片核实。
func goodReview() CardCheck {
	f, _ := sampleCard()
	k := f.basis
	return CardCheck{Frozen: k, Current: k, Checker: profileGrant("checkCard", "reviewer"), PhotoViewed: true, Recognition: "MATCH", OwnerConfirmed: true}
}

// TestPER0027Review 经办和代理回避，缺任一在职范围不能办理，旧核对不能复用。
func TestPER0027Review(t *testing.T) {
	r := goodReview()
	require.Equal(t, "APPLY", r.Next())
	for _, actor := range []string{"alias", "handler", "employee"} {
		r.Checker.Actor = actor
		require.Equal(t, "REASSIGN", r.Next())
	}
	// 被代理人也要回避并具备完整权限。
	r = goodReview()
	r.Checker.Principal, r.Checker.PrincipalWorks = "handler", []int64{2, 3}
	require.Equal(t, "REASSIGN", r.Next())
	r.Checker = per.ProfileGrant{}
	require.Equal(t, "REASSIGN", r.Next())
	r = goodReview()
	r.Checker.Works = []int64{2}
	require.Equal(t, "REASSIGN", r.Next())
	r.Current.Scope.Submitter.Authority = "renewed"
	require.Equal(t, "INVALID", r.Next())
}

// TestPER0027SubmitterChange 核卡前重查原提交人的代次和每一项委托依据。
func TestPER0027SubmitterChange(t *testing.T) {
	for _, edit := range approvalEdits() {
		r := goodReview()
		r.Frozen.Scope.Submitter.Epoch = 2
		delegateApprover(&r.Frozen.Scope.Submitter)
		r.Current.Scope.Submitter = r.Frozen.Scope.Submitter
		require.Equal(t, "APPLY", r.Next())
		edit(&r.Current.Scope.Submitter)
		require.Equal(t, "INVALID", r.Next())
	}
}

// TestPER0027Photo 自动识别不替代核看，差异须核本人并写原因，非本人卡始终退回。
func TestPER0027Photo(t *testing.T) {
	r := goodReview()
	r.PhotoViewed = false
	require.Equal(t, "DENY", r.Next())
	r.PhotoViewed = true
	// 过期、模糊、无姓名和材料差异均需额外核实。
	for _, state := range []string{"DIFFERENCE", "BLURRED", "UNNAMED", "EXPIRED"} {
		r.Recognition, r.Explanation = state, ""
		require.Equal(t, "SUPPLEMENT", r.Next())
		r.Explanation = "已当面核本人"
		require.Equal(t, "APPLY", r.Next())
	}
	// P53 识别不可用时按人工核对，已核实本人且看过照片不需要伪造差异。
	r.Recognition, r.Explanation = "UNAVAILABLE", ""
	require.Equal(t, "APPLY", r.Next())
	r.Explanation = "已当面核本人"
	require.Equal(t, "APPLY", r.Next())
	r.OtherOwner = true
	require.Equal(t, "RETURNED", r.Next())
	r.Current.Edition++
	require.Equal(t, "INVALID", r.Next())
}
