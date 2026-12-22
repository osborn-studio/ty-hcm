package directory

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accesscase"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"time"
)

// accessCheck 对一组候选使用同一快照和业务身份。
type accessCheck struct {
	tx     *ent.Tx               // 锁内业务事务
	actor  roles.Actor           // 实际发起人
	target uint32                // 被核验账号
	cases  []accesscase.Case     // 服务端受控业务事实
	input  accesscase.Input      // 已复验的有效来源
	check  scopeproof.Inspection // 完整范围与拒绝
}

// load 在一个核验时刻批量取所有来源，不按列表逐条查询。
func (x *accessCheck) load(ctx context.Context, key scopeproof.Key) error {
	var err error
	x.target = key.UserID
	x.cases, err = accesscase.Load(key.TenantID, key.BookID)
	if err != nil {
		return err
	}
	x.check, err = scopeproof.Inspect(ctx, x.tx.Client(), key, x.input.Catalog)
	x.input.At, x.input.MemberID, x.input.Rows = key.At, int64(key.MembershipID), x.check.Rows
	return err
}

// decide 本人列表、真实访问和模拟必须走完全相同的权限核验。
func (x *accessCheck) decide(c accesscase.Case) *api.AccessDecision {
	in := x.input
	in.Denied = x.check.Denied(in.Catalog, c.ItemID, c.ObjectID)
	return c.Decide(in)
}

// find 仅按受控标识查找，客户端无权自报业务状态或制单人。
func (x *accessCheck) find(id string) (accesscase.Case, error) {
	for _, c := range x.cases {
		if c.ID == id {
			return c, nil
		}
	}
	return accesscase.Case{}, ErrForbidden
}

// audit 核验来源和结果可追溯，正文、敏感字段和登录凭据不落日志。
func (x *accessCheck) audit(ctx context.Context, code string, c accesscase.Case, d *api.AccessDecision) error {
	trace := rand.Text()
	outcome := "DENIED"
	if d.Allowed {
		outcome = "ALLOWED"
	}
	data, err := json.Marshal(map[string]any{"case": c.ID, "item": c.ItemID, "object": c.ObjectID, "at": d.At, "origin": d.Origin, "member": x.input.MemberID})
	if err != nil {
		return err
	}
	event, err := x.tx.HcmEvent.Create().SetTenantID(int64(x.actor.TenantID)).SetBookID(x.actor.BookID).SetTraceID(trace).
		SetActorKey(accessPrincipal(x.actor)).SetObjectKey(fmt.Sprintf("user:%d", x.target)).SetEventCode(code).
		SetOutcome(outcome).SetReasonCode(d.Reason).SetDetails(data).Save(ctx)
	if err == nil {
		d.AuditId = fmt.Sprint(event.ID)
	}
	return err
}

// simulationTime 未指定核验时刻时使用数据库时钟。
func (x *accessAdmin) simulationTime(value string) (time.Time, error) {
	if value == "" {
		return x.Now, nil
	}
	at, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || at.IsZero() {
		return time.Time{}, ErrInvalid
	}
	return at, nil
}

// Simulate 不改变登录人、选账和业务数据，模拟记录独立落入审计。
func (u UserEditor) Simulate(ctx context.Context, q *api.AccessSimulation) (*api.AccessDecision, error) {
	x := accessAdmin{user: u, id: q.GetUserId()}
	var out *api.AccessDecision
	err := x.run(ctx, false, func(ctx context.Context) error {
		at, err := x.simulationTime(q.At)
		if err != nil {
			return err
		}
		check := accessCheck{tx: x.Tx, actor: x.Actor, input: accesscase.Input{Person: x.target.PersonKey, Catalog: x.grants.Catalog}}
		if err := check.load(ctx, x.targetKey(at)); err != nil {
			return err
		}
		c, err := check.find(q.CaseId)
		if err != nil || !x.offered(c) {
			return ErrForbidden
		}
		out = check.decide(c)
		return check.audit(ctx, "ACCESS_SIMULATE", c, out)
	})
	return out, err
}
