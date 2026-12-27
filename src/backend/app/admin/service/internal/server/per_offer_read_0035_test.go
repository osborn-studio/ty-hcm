// 本人用再次核权的受控查阅取发单安排，不能依赖展示端过滤薪酬后台字段。
package server_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0035OfferRead 独立登录人查看本单金额，失权及过版后拒绝重读。
func TestPER0035OfferRead(t *testing.T) {
	a := onboardSetup(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	first, err := time.Parse(time.DateOnly, time.Now().UTC().Format(time.DateOnly))
	ensure(t, err)
	f, v := offer0034(t, a, first)
	o := &originals21{approvalEnv: a}
	v.Store = data.SecretRepo{DB: db, Keys: keys0034(t, "OFFER"), Uses: data.UseGuard{Clock: o, Scopes: o.scopes}}
	ensure(t, f.issueOffer0034(ctx, v))
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	self := self0035(t, a, d)
	// 查阅记录只在当前本人成功提交许可后产生。
	before := db.HcmPerViewLog.Query().CountX(ctx)
	a.offerRead0035(t, self, v)
	db.HcmPerDocket.UpdateOne(d).SetStage("CANCELLED").AddVersion(1).ExecX(ctx)
	if _, err = self.Offer(ctx, v.Store); err == nil {
		t.Fatal("旧页显示工资")
	}
	self.Page.Version++
	if _, err = self.Offer(ctx, v.Store); err == nil || db.HcmPerViewLog.Query().CountX(ctx) != before+1 {
		t.Fatal("取消后仍查阅工资")
	}
}

// offerRead0035 投影不携带工资组和审批数据，非本人不可凭当前单据引用回读。
func (a *approvalEnv) offerRead0035(t *testing.T, self data.EntryReader, v data.ManualOffer) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	denied := self
	denied.Grant.Root = "other"
	if _, err := denied.Offer(ctx, v.Store); err == nil {
		t.Fatal("他人读取安排")
	}
	offer, err := self.Offer(ctx, v.Store)
	ensure(t, err)
	raw, err := json.Marshal(offer)
	ensure(t, err)
	if bytes.Contains(raw, []byte(v.Terms.PayGroup)) || offer.PayAmount != v.Terms.Arrangement.PayAmount || offer.Department != "4001" || offer.Location != "S1" {
		t.Fatal("未返回实际核准安排或暴露后台字段")
	}
}
