// 待核清单只列尚未处理的申请，不含人员姓名和证件内容。
package allocation

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/accountdirectory"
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
	Lone      bool                  // 除发起人和受让人外，此刻没有管理员能核准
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
	out := make([]GrantHold, 0, len(rows))
	// 申请内容缺失时整份清单报错，不静默漏项。
	for _, r := range rows {
		h, err := readHold(r, details[r.ID])
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	if err = x.markLone(out); err != nil {
		return nil, err
	}
	return out, x.attachJobs(out)
}

// readHold 发起人只取账号编号，姓名由页面按原有名册显示。
func readHold(r *ent.HcmCommand, raw []byte) (GrantHold, error) {
	h := GrantHold{ID: r.ID, At: r.CreatedAt}
	if err := json.Unmarshal(raw, &h.Detail); err != nil {
		return h, err
	}
	var first roles.Actor
	err := readPrincipal(r.ActorKey, &first)
	h.Initiator = first.UserID
	return h, err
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

// holdCrew 判断有没有人能核准时用到的事实，整份清单只取一次。
type holdCrew struct {
	here []reviewer                      // 能在本账套核准的管理员
	all  []reviewer                      // 同时管着全部启用账套的管理员
	rows map[uint32]accountdirectory.Row // 在本账套看得到的受让账号
}

// markLone 标出此刻没有人能核准的申请。
func (x *operation) markLone(rows []GrantHold) error {
	// 没有待核申请时不需要查资格。
	if len(rows) == 0 {
		return nil
	}
	f, err := x.crew(rows)
	if err != nil {
		return err
	}
	// 事实已经一次取齐，逐份只做比对，不再查库。
	for i := range rows {
		rows[i].Lone = x.lone(f, rows[i])
	}
	return nil
}

// crew 核准资格与核准接口一致：本账套有记录的受让人由本账套管理员核准，没有记录的要求管全部启用账套。
func (x *operation) crew(rows []GrantHold) (holdCrew, error) {
	var f holdCrew
	ids := recipients(rows)
	scope := accountdirectory.Scope{TenantID: x.actor.TenantID, BookID: x.actor.BookID, At: x.now}
	var err error
	// 看不到或已删除的账号不在结果里。
	if f.rows, err = accountdirectory.Pick(x.ctx, x.tx.Client(), scope, ids); err != nil {
		return f, err
	}
	if f.here, err = x.reviewers(); err != nil || len(f.rows) == len(ids) {
		return f, err
	}
	// 有受让人在本账套没有记录，再查谁管着全部启用账套。
	shared := *x
	shared.actor.RequireShared = true
	f.all, err = shared.reviewers()
	return f, err
}

// recipients 受让账号，同一个人有几份申请时只算一次。
func recipients(rows []GrantHold) []uint32 {
	ids := make([]uint32, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.Detail.User)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// lone 发起人、受让人及其其他账号都不算能核准的人。
func (x *operation) lone(f holdCrew, h GrantHold) bool {
	user, list := h.Detail.User, f.here
	row, seen := f.rows[user]
	// 核准接口对没有记录的受让人改用全企业复验，这里同样处理。
	if !seen {
		list = f.all
	}
	people := []string{x.catalog.ManagerKey(h.Initiator), x.catalog.ManagerKey(user), row.PersonKey}
	return !slices.ContainsFunc(list, func(v reviewer) bool {
		return v.user != h.Initiator && v.user != user && !slices.Contains(people, v.key)
	})
}
