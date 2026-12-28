// 本人入口通过正式 HTTP 办理，数据库仅核对落账结果。
package server_test

import (
	"context"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
	"time"
)

// TestPER0035ProgressHTTP 用同一入职单的已核报到事实投影终止，不带出查证内容。
func TestPER0035ProgressHTTP(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	v, ap := x.approve0037(t, x.register0037(t))
	x.arrive0037(t, v, ap)
	f := x.relogin0035(t, v)
	x.db.Client.HcmPerDocket.Intercept(projectProgress0035(v.d.ID, true))
	view := v.selfRead0037(t, f)
	require.Equal(t, "已报到，本次入职未办成，请联系 HR", view["message"])
	require.Empty(t, view["offer"])
	require.Empty(t, view["values"])
	require.Empty(t, view["actions"])
}

// TestPER0035RescheduleHTTP 仍保留原安排时，从密封原日和原单的新生效日显示改期。
func TestPER0035RescheduleHTTP(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	v, f := x.selfOpen0035(t, x.register0037(t))
	v.selfSave0037(t, f, x.person.details0037())
	old := v.d.EffectiveOn.Format(time.DateOnly)
	next := v.d.EffectiveOn.AddDate(0, 0, 1).Format(time.DateOnly)
	x.db.Client.HcmPerDocket.Intercept(projectProgress0035(v.d.ID, false))
	view := v.selfRead0037(t, f)
	require.Equal(t, old, view["offer"].(object)["previousStart"])
	require.Equal(t, next, view["offer"].(object)["start"])
	require.Equal(t, x.person.Name, view["values"].(object)["name"])
}

// projectProgress0035 改期、终止写入口尚未合入，只在读时投影同一单的阶段或业务日。
func projectProgress0035(id int64, closed bool) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			result, err := next.Query(ctx, q)
			rows, _ := result.([]*ent.HcmPerDocket)
			for _, r := range rows {
				if r.ID != id {
					continue
				}
				// 两个投影互斥，不改已核报到事实和原密封安排。
				if closed {
					r.Stage = "TERMINATED"
				} else if r.EffectiveOn != nil {
					day := r.EffectiveOn.AddDate(0, 0, 1)
					r.EffectiveOn = &day
				}
			}
			return result, err
		})
	})
}
