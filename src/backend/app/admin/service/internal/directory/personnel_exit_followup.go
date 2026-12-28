// 同一工作逐项接续原交接。月份不能替代某一天的已采用凭据。
package directory

import (
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// exitItemUse 按原清单序号引用各期现行明细，不用更正的申请号重建原事项。
type exitItemUse struct {
	Source   perstore.FollowupSource // 同一工作和受控事项号。
	Key      string                  // 与逐日更正入口共用的稳定键。
	Owner    int64                   // 现行责任成员。
	Existing []exitItemRef           // 已有的实际投递和版本。
}

// exitItemRef 仅引用已核实记录，不在确认页带出薪酬依据。
type exitItemRef struct {
	ID, Edition, Version, Owner int64  // 既有明细与现行责任人。
	Day                         string // 实际覆盖日，无法查证时为空。
	Instruction                 string // 已投递只能查原号。
	State                       string // 已有未结、在途或已结状态。
	Receipt                     string // 同一工作已确认的实际回执。
}

// itemOwner 指定成员优先，原经办和提交人同名时取本人成员，其余按成员号稳定选择。
func (v *exitReview) itemOwner(key string) int64 {
	for _, a := range []flow.Actor{v.Value.Owner, v.Value.Submitter} {
		if key != "" && a.PersonKey == key && a.MemberID != 0 {
			return int64(a.MemberID)
		}
	}
	if id := v.memberByKey(key); id != 0 {
		return id
	}
	return v.owners.docket.OwnerMember
}

// memberByKey 同一自然人的多个成员按最小成员号归属，不受集合遍历顺序影响。
func (v *exitReview) memberByKey(key string) int64 {
	var id int64
	for _, m := range v.team.Members {
		if m.Person == key || fmt.Sprint(m.MembershipID) == key {
			if id == 0 || int64(m.MembershipID) < id {
				id = int64(m.MembershipID)
			}
		}
	}
	// 未命中时返回零值，由调用方回落到原单经办。
	return id
}

// exitUses 锁定同一工作所有现行明细，按受控来源和真实期间逐项归并。
func (v *exitReview) exitUses() ([]exitItemUse, error) {
	job := v.job
	episode := fmt.Sprintf("WORK.%d", job.ID)
	if job.EpisodeKey != nil {
		episode = *job.EpisodeKey
	}
	// 按真实来源核对稳定键。
	uses, keys := []exitItemUse{}, []string{}
	for _, item := range v.body.Term.Items {
		kind := item.Kind
		if kind == "SETTLEMENT" {
			kind = "PAY"
		}
		source := perstore.FollowupSource{TenantID: job.TenantID, Episode: episode, Kind: kind, Origin: item.Item}
		key, err := source.ItemKey()
		if err != nil {
			return nil, err
		}
		// 所有同一事项的月份或日件共用稳定键。
		uses = append(uses, exitItemUse{Source: source, Key: key, Owner: v.itemOwner(item.Owner)})
		keys = append(keys, key)
	}
	return uses, v.readUses(uses, keys)
}

// readUses 只认本人的本工作和原公司，跨工作原件不能借用。
func (v *exitReview) readUses(uses []exitItemUse, keys []string) error {
	j := v.job
	rows, err := v.Tx.HcmPerFollowup.Query().Where(f.TenantID(j.TenantID), f.BookID(v.row.BookID), f.EmploymentID(j.ID), f.ItemKeyIn(keys...), f.SupersededAtIsNil()).Order(ent.Asc(f.FieldID)).ForUpdate().All(v.ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	refs, err := v.itemReferences(rows)
	if err != nil {
		return err
	}
	return v.assignUses(uses, rows, refs)
}

// assignUses 只有确有日覆盖时才归入对应月份。
func (v *exitReview) assignUses(uses []exitItemUse, rows []*ent.HcmPerFollowup, refs map[int64]exitItemRef) error {
	j := v.job
	for idx, item := range v.body.Term.Items {
		for _, row := range rows {
			if row.ItemKey != uses[idx].Key || row.FromDay != nil && row.FromDay.Format("2006-01") != item.Period {
				continue
			}
			if row.CompanyKey != j.EmployerKey || row.SubjectKey != v.owners.docket.SubjectKey || row.OriginLineKey != item.Item || row.Kind != uses[idx].Source.Kind {
				return ErrConflict
			}
			uses[idx].Existing = append(uses[idx].Existing, refs[row.ID])
		}
	}
	return nil
}

// itemReferences 逐日工作项以实际投递和下游回执共同证明，人工项不产生回执。
func (v *exitReview) itemReferences(rows []*ent.HcmPerFollowup) (map[int64]exitItemRef, error) {
	var ids []int64
	for _, row := range rows {
		if row.Routing == "WORK" {
			ids = append(ids, row.ID)
		}
	}
	j := v.job
	// 批量核每个日件的真实回执。
	handoffs, err := v.Tx.HcmPerHandoff.Query().Where(h.TenantID(j.TenantID), h.BookID(v.row.BookID), h.EmploymentID(j.ID), h.FollowupIDIn(ids...), h.FormatCode("PER_DAY")).ForShare().All(v.ctx)
	if err != nil {
		return nil, err
	}
	deliveries, err := v.Tx.HcmPerDelivery.Query().Where(d.TenantID(j.TenantID), d.BookID(v.row.BookID), d.Kind("HANDOFF"), d.FollowupIDIn(ids...)).ForShare().All(v.ctx)
	if err != nil {
		return nil, err
	}
	// 各表按原持久号核对，不能借上一个月的已结结果。
	return exitReferences(rows, handoffs, deliveries)
}

// exitReferences 每份引用必须对应当前明细。缺实际采用凭据则保持待核。
func exitReferences(rows []*ent.HcmPerFollowup, hand []*ent.HcmPerHandoff, deliveries []*ent.HcmPerDelivery) (map[int64]exitItemRef, error) {
	hs := map[int64]*ent.HcmPerHandoff{}
	ds := map[int64]*ent.HcmPerDelivery{}
	for _, row := range hand {
		hs[valueOf(row.FollowupID)] = row
	}
	for _, row := range deliveries {
		ds[valueOf(row.FollowupID)] = row
	}
	refs := map[int64]exitItemRef{}
	for _, row := range rows {
		ref := exitItemRef{ID: row.ID, Edition: row.Edition, Version: row.Version, Owner: row.OwnerMember, State: row.Status}
		if row.FromDay != nil {
			ref.Day = row.FromDay.Format(time.DateOnly)
		}
		// 在途与人工件不能转为已采用。
		if row.Routing == "WORK" && !ref.match(row, hs[row.ID], ds[row.ID]) {
			return nil, ErrConflict
		}
		refs[row.ID] = ref
	}
	return refs, nil
}

// match 投递原号、真实来源、已确认下游和采用覆盖日必须一致。
func (r *exitItemRef) match(row *ent.HcmPerFollowup, h *ent.HcmPerHandoff, d *ent.HcmPerDelivery) bool {
	source, key, err := perstore.FollowupKeys(row.ID)
	if err != nil || h == nil || d == nil || valueOf(row.HandoffID) != h.ID || h.SourceItem != source || h.InstructionKey != key || d.InstructionKey != key || row.RevisionID != h.RevisionID || row.RevisionID != valueOf(d.RevisionID) {
		return false
	}
	r.Instruction = key
	if row.FromDay == nil || h.PeriodKey != row.FromDay.Format("D20060102") || row.UntilDay == nil || !row.UntilDay.Equal(row.FromDay.AddDate(0, 0, 1)) {
		r.State = "VERIFY"
		return true
	}
	r.checkReceipt(row, h, d)
	return true
}

// checkReceipt 已确认且实际回执可证的逐日件才能计入更正差异。
func (r *exitItemRef) checkReceipt(row *ent.HcmPerFollowup, h *ent.HcmPerHandoff, d *ent.HcmPerDelivery) {
	if row.Status == "CLOSED" && row.ClosedAt != nil && h.State == "CONFIRMED" && d.State == "SUCCESS" && valueOf(d.ReceiptKey) != "" && valueOf(d.ReceiptRef) != "" && valueOf(h.ReceiptRef) != "" {
		r.Receipt = *h.ReceiptRef
	} else if row.Status == "CLOSED" {
		r.State = "VERIFY"
	}
}

// projectUses 已承接日件不展示虚构月指令，缺少整月闭环时只显示待核。
func (v *exitReview) projectUses(out *api.PersonnelApprovalReceipt) {
	for idx, row := range out.ExitItems {
		if idx >= len(v.uses) || row.State == "NOT_APPLICABLE" || row.Kind == "PAID" {
			continue
		}
		u := v.uses[idx]
		if len(u.Existing) > 0 {
			row.Instruction = ""
			if len(u.Existing) == 1 {
				row.Instruction = u.Existing[0].Instruction
				row.Owner = fmt.Sprint(u.Existing[0].Owner)
			}
		}
		// 保留月件在途状态，不能改成人工结清。
		if row.State == "PENDING" {
			row.State = "VERIFY"
		}
	}
}

// covered 仅有效逐日事项沿用原件，普通无日待核仍要保留原月交接。
func (u exitItemUse) covered() bool {
	for _, ref := range u.Existing {
		if ref.Day != "" {
			return true
		}
	}
	return false
}

// appliedDays 更正只为实际补回期间中已采用的原日件登记差异依据，不将来源凭据当成金额或重发指令。
func (v *exitReview) appliedDays() error {
	uses, err := v.exitUses()
	if err != nil {
		return err
	}
	first := v.recovery.From.Format(time.DateOnly)
	seen := map[int64]bool{}
	for _, u := range uses {
		for _, ref := range u.Existing {
			if ref.Receipt == "" || seen[ref.ID] || ref.Day < first || v.link.Last != "" && ref.Day > v.link.Last {
				continue
			}
			// 自然结束之后的期间不得计入。日期延后到今天或未来时只算到新末日。
			if end := v.restore.Until; end != nil && ref.Day >= end.Format(time.DateOnly) {
				continue
			}
			seen[ref.ID] = true
			v.restore.AppliedDays = append(v.restore.AppliedDays, ref)
		}
	}
	return nil
}
