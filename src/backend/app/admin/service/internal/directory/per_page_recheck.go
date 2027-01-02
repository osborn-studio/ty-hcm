// 清单提示补核前先比对依据，和批准入口同一口径，没变就不打扰经办。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// recheckRow 一张由本人经办、正在等批准的关联单。
type recheckRow struct {
	t      *approvalTicket            // 关联单当前修订。
	actor  flow.Actor                 // 实际经办，也就是当前用户。
	day    string                     // 办理地当天。
	latest *ent.HcmPerEvidence        // 最近一次核查记录。
	scope  *perstore.ExitRecoveryItem // 恢复在职时要核的范围，不需要时为空。
}

// recheckExits 成批算出哪些关联单要补核，结果只用于清单，批准时仍在锁内重查。
func (x *workSession) recheckExits(rows []*pageTicket) error {
	links := recheckRows(rows)
	if len(links) == 0 {
		return nil
	}
	if err := x.latestChecks(links); err != nil {
		return err
	}
	g := &perstore.ExitRecoveryPage{Tenant: int64(x.Actor.TenantID), At: x.Now} // 先收齐，再一次取数
	for _, v := range links {
		if v.prepare(); v.scope != nil {
			g.Items = append(g.Items, v.scope)
		}
	}
	if err := g.Load(x.ctx, x.Tx); err != nil {
		return err
	}
	for _, v := range links {
		v.t.recheckDue = v.due()
	}
	return nil
}

// recheckRows 同一关联单可能挂在几行下，只算一次，别人经办的不算。
func recheckRows(rows []*pageTicket) []*recheckRow {
	var out []*recheckRow
	seen := map[int64]bool{}
	for _, p := range rows {
		for _, t := range p.exitLinks {
			if seen[t.row.ID] || t.Value.State != "PENDING" || !t.recheckHandler() {
				continue
			}
			seen[t.row.ID] = true
			out = append(out, &recheckRow{t: t, actor: workActor(t.me)})
		}
	}
	return out
}

// latestChecks 一次取回各修订的核查记录，按先后保留最新一份。
func (x *workSession) latestChecks(links []*recheckRow) error {
	byID, ids, keys := map[int64]*recheckRow{}, []int64{}, []string{}
	for _, v := range links {
		byID[v.t.row.ID] = v
		ids, keys = append(ids, v.t.row.ID), append(keys, recheckKey(v.t.row.ID))
	}
	// 按先后排序，后写的覆盖先写的。
	rows, err := x.Tx.HcmPerEvidence.Query().Where(e.TenantID(int64(x.Actor.TenantID)), e.BookID(x.Actor.BookID), e.RevisionIDIn(ids...), e.EventKeyIn(keys...)).
		Order(ent.Asc(e.FieldID)).All(x.ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		byID[row.RevisionID].latest = row
	}
	return nil
}

// prepare 先定当天和核查起点，原截止未过且尚未离职的改动不涉及现行资料。
func (v *recheckRow) prepare() {
	l, now := v.t.body.ExitLink, v.t.Now
	day, err := exitDay(l.Source, now)
	if err != nil {
		return
	}
	v.day = day
	// 不用核现行资料的，比较核查日和经办就够。
	if !l.needsRecovery(now, day) {
		return
	}
	facts, err := l.recoveryFrom(l.Source, now)
	if err != nil {
		v.day = ""
		return
	}
	v.scope = &perstore.ExitRecoveryItem{Owner: v.t.owners.docket, Facts: facts}
}

// needsRecovery 已离职更正都要核，未确认的改动只在原截止已过且当天仍在职时才核。
func (l exitLink) needsRecovery(now time.Time, day string) bool {
	if l.Action == "RESTORE_EXIT" {
		return true
	}
	st, err := l.Source.At(now)
	return err == nil && st.OffRoster && (l.Last == "" || l.Last >= day)
}

// due 没有有效记录、算不清或依据有变都要补核，不能让批准入口拦下却无人知道。
func (v *recheckRow) due() bool {
	checked, ok := checkedBasis(v.latest, v.actor)
	if !ok || v.day == "" || v.scope != nil && v.scope.Err != nil {
		return true
	}
	var facts *perstore.ExitRecovery
	if v.scope != nil {
		facts = v.scope.Facts
	}
	return checked != v.t.exitCheck(v.actor, v.day, facts)
}
