// P55 按核准月薪组和小时工组分别发起，验证密封安排在本人查阅后仍具有完整的工资单位。
package server_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0034OfferUnits 相同的授权、岗位和人员场景，分别核实两种真实密封载荷。
func TestPER0034OfferUnits(t *testing.T) {
	cases := []struct {
		group  string // 工资组仅内部可见。
		amount string // 受控金额。
		unit   string // 核准单位。
	}{{"monthly", "8100.50", "元/月"}, {"hourly", "36.25", "元/小时"}}
	for _, item := range cases {
		t.Run(item.group, func(t *testing.T) {
			a := onboardSetup(t)
			ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
			first, err := time.Parse(time.DateOnly, time.Now().UTC().Format(time.DateOnly))
			ensure(t, err)
			f, v := offer0034(t, a, first)
			// 工资组提供币种和单位，不能由本人改变原安排。
			v.Terms.PayGroup, v.Terms.Unit, v.Terms.Arrangement.PayAmount = item.group, item.unit, item.amount
			o := &originals21{approvalEnv: a}
			v.Store = data.SecretRepo{DB: db, Keys: keys0034(t, "OFFER"), Uses: data.UseGuard{Clock: o, Scopes: o.scopes}}
			ensure(t, f.issueOffer0034(ctx, v))
			verifyPay0034(t, self0035(t, a, db.HcmPerDocket.Query().OnlyX(ctx)), v)
		})
	}
}

// verifyPay0034 不在含工资的对象上用通用调试打印。
func verifyPay0034(t *testing.T, self data.EntryReader, v data.ManualOffer) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	other := self
	other.Grant.Root = "unrelated"
	if out, err := other.Offer(ctx, v.Store); err == nil || out != (per.EntryArrangement{}) {
		t.Fatal("非本人取得安排")
	}
	got, err := self.Offer(ctx, v.Store)
	ensure(t, err)
	if got.PayUnit != v.Terms.Unit || got.Currency != "CNY" || got.PayAmount != v.Terms.Arrangement.PayAmount {
		t.Fatal("本人安排缺少核准的金额、币种或算薪单位")
	}
	// 没有通过展示层再过滤，投影本身不能暴露内部选择。
	raw, err := json.Marshal(got)
	ensure(t, err)
	for _, hidden := range []string{v.Terms.PayGroup, "Capacity", "Reason", "PayGroup", "Approval"} {
		if bytes.Contains(raw, []byte(hidden)) {
			t.Fatal("本人安排夹带内部信息")
		}
	}
}
