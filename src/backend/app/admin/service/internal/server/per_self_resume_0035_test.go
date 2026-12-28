// 工作恢复先办时，未送审的本人单重新按在职范围办理。
package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0035ResumeBeforeDeclareHTTP 现值相同和换版两种恢复均重新按本单现况确认。
func TestPER0035ResumeBeforeDeclareHTTP(t *testing.T) {
	for _, kind := range []string{"SAME", "CHANGED"} {
		t.Run(kind, func(t *testing.T) { resumeBeforeDeclare0035(t, kind) })
	}
}

// resumeBeforeDeclare0035 先截止重登，再在本人声明之前恢复原工作。
func resumeBeforeDeclare0035(t *testing.T, kind string) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	v, f := x.selfOpen0035(t, x.register0037(t))
	old := v.selfRead0037(t, f)
	for _, kind := range []string{"ID_BOTH", "BANK_CARD"} {
		v.selfPhoto0037(t, f, kind)
	}
	if kind == "CHANGED" {
		v.selfDeclare0037(t, f, v.selfRead0037(t, f))
	}
	// 只改变原工作的查询结果，沿用既有截止模拟。
	restore := x.pauseWork0035(first.ID)
	f.call(t, selfRead0037Path, object{"caseId": old["caseId"]}, 401)
	f = x.relogin0035(t, v)
	v.resumePhotos0035(t, f, kind)
	restore()
	v.resumeDeclare0035(t, x, f, kind)
}

// resumePhotos0035 同版场景已拍齐，换版场景还缺卡照。
func (v *intake0035) resumePhotos0035(t *testing.T, f *fixture, kind string) {
	v.selfRead0037(t, f)
	v.selfPhoto0037(t, f, "ID_BOTH")
	if kind == "SAME" {
		v.selfPhoto0037(t, f, "BANK_CARD")
	}
}

// pauseWork0035 关闭模拟截止后，数据库原有工作重新可见。
func (x *formal0037) pauseWork0035(id int64) func() {
	var restored atomic.Bool
	x.db.Client.HcmPerEmployment.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		ended := endWork0035(id).Intercept(next)
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			if restored.Load() {
				return next.Query(ctx, q)
			}
			return ended.Query(ctx, q)
		})
	}))
	return func() { restored.Store(true) }
}

// resumeDeclare0035 无缺件时仅确认现值，缺件只补本单，声明后保留共用引用。
func (v *intake0035) resumeDeclare0035(t *testing.T, x *formal0037, f *fixture, kind string) {
	if kind == "CHANGED" {
		sharedSwap0035{x: x, v: v, field: "NAME", value: "恢复新姓名"}.swap(t)
	}
	view := v.selfRead0037(t, f)
	if kind == "CHANGED" {
		require.Equal(t, "恢复新姓名", view["values"].(object)["name"])
		require.Contains(t, view["allowed"], "bank.photo")
		require.NotContains(t, fmt.Sprint(view["allowed"]), "identity.photo")
		v.selfPhoto0037(t, f, "BANK_CARD")
		view = v.selfRead0037(t, f)
	}
	// 同版恢复也必须重认；不得从旧截止流程生成新卡。
	require.Len(t, view["confirm"], 6)
	require.NotContains(t, fmt.Sprint(view["allowed"]), "bank.number")
	require.NotContains(t, fmt.Sprint(view["allowed"]), "bank.photo")
	require.NotContains(t, fmt.Sprint(view["allowed"]), "identity.photo")
	v.selfDeclare0037(t, f, view)
	var c data.FormContent
	require.NoError(t, json.Unmarshal(v.d.Form, &c))
	require.False(t, c.Retake)
	require.Equal(t, "SHARED", c.Fields["bank.number"].Source)
}
