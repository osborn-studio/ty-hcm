// 本人入口通过正式 HTTP 办理，数据库仅核对落账结果。
package server_test

import (
	"context"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
	"time"
)

// TestPER0035CutoffHTTP 最后一份工作的实际截止跨过公司日界，重新登录须重拍并确认。
func TestPER0035CutoffHTTP(t *testing.T) {
	for _, stage := range []string{"VERIFY", "FILL", "SUPPLEMENT"} {
		t.Run(stage, func(t *testing.T) { selfCutoff0035(t, stage) })
	}
}

// selfCutoff0035 先办成首家公司，再为另一家发单，保留先前换版产生的待确认项。
func selfCutoff0035(t *testing.T, stage string) {
	t.Helper()
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	v, f := x.selfOpen0035(t, x.register0037(t))
	v.selfRead0037(t, f)
	v.selfPhoto0037(t, f, "ID_BOTH")
	v.selfPhoto0037(t, f, "BANK_CARD")
	// 待核和补交必须先由本人完成一次真实声明。
	if stage != "FILL" {
		v.selfDeclare0037(t, f, v.selfRead0037(t, f))
	}
	if stage == "SUPPLEMENT" {
		sharedSwap0035{x: x, v: v, field: "NAME", value: "合成新名"}.swap(t)
	}
	old := v.selfRead0037(t, f)
	require.Equal(t, stage, old["stage"])
	// 仅模拟工作查询所见的日界，不写业务表、账号、权限、照片或办理状态。
	x.db.Client.HcmPerEmployment.Intercept(endWork0035(first.ID))
	f.call(t, selfRead0037Path, object{"caseId": old["caseId"]}, 401)
	v.retake0035(t, x.relogin0035(t, v), old)
}

// endWork0035 此分支尚未合入离职入口，仅读取时投影原工作的半开截止。
func endWork0035(id int64) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			result, err := next.Query(ctx, q)
			jobs, _ := result.([]*ent.HcmPerEmployment)
			for _, j := range jobs {
				if j.ID == id {
					day := time.Now().UTC().AddDate(0, 0, -1)
					j.ValidUntil = &day
				}
			}
			return result, err
		})
	})
}

// retake0035 旧件即使在原单也不能重新声明，第一张重拍不能覆盖第二张的基线。
func (v *intake0035) retake0035(t *testing.T, f *fixture, old object) {
	t.Helper()
	view := v.selfRead0037(t, f)
	require.NotEqual(t, old["version"], view["version"])
	if old["stage"] != "FILL" {
		require.Equal(t, "SUPPLEMENT", view["stage"])
	}
	require.Contains(t, view["allowed"], "identity.photo")
	require.Contains(t, view["allowed"], "bank.photo")
	require.Len(t, view["confirm"], 6)
	require.Equal(t, old["values"].(object)["name"], view["values"].(object)["name"])
	// 每次补一项，另一项仍沿用截止时的旧件基线。
	for _, kind := range []string{"ID_BOTH", "BANK_CARD"} {
		body := v.selfBody0037(t, nil)
		body["truth"], body["confirm"] = true, view["confirm"]
		f.call(t, "my-entry/declare", body, 409)
		v.selfPhoto0037(t, f, kind)
	}
	v.selfDeclare0037(t, f, v.selfRead0037(t, f))
	require.Equal(t, "VERIFY", v.selfRead0037(t, f)["stage"])
}

// TestPER0035RetakeSplitHTTP 原来分开拍摄的两面不能在截止后只换一面就继续提交。
func TestPER0035RetakeSplitHTTP(t *testing.T) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	v, f := x.selfOpen0035(t, x.register0037(t))
	old := v.selfRead0037(t, f)
	for _, kind := range []string{"ID_FRONT", "ID_BACK", "BANK_CARD"} {
		v.selfPhoto0037(t, f, kind)
	}
	// 跨日截止后旧会话不可写，重登也不能借用原来的另一面。
	x.db.Client.HcmPerEmployment.Intercept(endWork0035(first.ID))
	f.call(t, selfRead0037Path, object{"caseId": old["caseId"]}, 401)
	v.splitReconfirm0035(t, x.relogin0035(t, v))
}

// splitReconfirm0035 新件必须含两个独立新面，补齐后才能声明。
func (v *intake0035) splitReconfirm0035(t *testing.T, f *fixture) {
	t.Helper()
	view := v.selfRead0037(t, f)
	v.selfPhoto0037(t, f, "ID_FRONT")
	v.selfPhoto0037(t, f, "BANK_CARD")
	body := v.selfBody0037(t, nil)
	body["truth"], body["confirm"] = true, view["confirm"]
	require.Contains(t, f.call(t, "my-entry/declare", body, 400)["message"], "identity.back")
	v.selfPhoto0037(t, f, "ID_BACK")
	v.selfDeclare0037(t, f, v.selfRead0037(t, f))
}
