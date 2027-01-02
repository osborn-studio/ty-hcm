// 待核清单只列尚未处理的申请，不含人员姓名和证件内容。
package allocation

import (
	"context"
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// GrantHold 是一份尚未处理的待核申请。
type GrantHold struct {
	ID        int64                 // 申请受理号
	Initiator uint32                // 发起账号
	At        time.Time             // 申请时刻
	Lone      bool                  // 目录内没有发起人以外的管理员，暂时无人可以核准
	Detail    grantbasis.HoldDetail // 申请内容
	Jobs      []HoldJob             // 受让人此刻可以作为依据的工作
}

// GrantHolds 按申请先后列出本账套全部未处理的待核申请。
func (s *Store) GrantHolds(ctx context.Context, a roles.Actor) ([]GrantHold, error) {
	var out []GrantHold
	err := s.within(ctx, a, roles.AccountOperation{}, func(x *operation) error {
		rows, err := x.openHolds()
		if err != nil {
			return err
		}
		out, err = x.describe(rows)
		return err
	})
	return out, err
}

// openHolds 已核准或已放弃的申请已经办结，不再出现在清单中。
func (x *operation) openHolds() ([]*ent.HcmCommand, error) {
	return x.tx.HcmCommand.Query().Where(c.TenantID(int64(x.actor.TenantID)), c.BookID(x.actor.BookID),
		c.ActionCode(grantbasis.HoldAction), c.Outcome("ACCEPTED")).Order(ent.Asc(c.FieldID)).All(x.ctx)
}

// describe 批量读取申请内容，并标出暂时无人可核准的申请。
func (x *operation) describe(rows []*ent.HcmCommand) ([]GrantHold, error) {
	details, err := x.holdDetails(rows)
	if err != nil {
		return nil, err
	}
	// 申请内容缺失时整份清单报错，不静默漏项。
	out := make([]GrantHold, 0, len(rows))
	for _, r := range rows {
		h := GrantHold{ID: r.ID, At: r.CreatedAt}
		if err = json.Unmarshal(details[r.ID], &h.Detail); err != nil {
			return nil, err
		}
		// 发起人只取账号编号，姓名由页面按原有名册显示。
		var first roles.Actor
		if err = readPrincipal(r.ActorKey, &first); err != nil {
			return nil, err
		}
		h.Initiator, h.Lone = first.UserID, x.lone(first.UserID, h.Detail.User)
		out = append(out, h)
	}
	return out, x.attachJobs(out)
}

// holdDetails 按受理号一次取回全部申请内容。
func (x *operation) holdDetails(rows []*ent.HcmCommand) (map[int64][]byte, error) {
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	events, err := x.tx.HcmEvent.Query().Where(e.CommandIDIn(ids...), e.EventCode(grantbasis.HoldAction)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int64][]byte, len(events))
	// 查询条件已经限定受理号，此处不会为空。
	for _, v := range events {
		out[*v.CommandID] = v.Details
	}
	return out, nil
}

// lone 发起人、受让人及其其他账号都不算第二位管理员。
func (x *operation) lone(first, user uint32) bool {
	one, two := x.catalog.ManagerKey(first), x.catalog.ManagerKey(user)
	for _, m := range x.catalog.Managers {
		if m.PersonKey != one && m.PersonKey != two {
			return false
		}
	}
	return true
}
