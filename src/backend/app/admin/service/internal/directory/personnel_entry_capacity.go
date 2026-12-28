// 只有原单受控发单能够表明免占，原有席位政策不能改变登记单的用工要求。
package directory

import (
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// capacityStore 复用登录人的原件服务，缺失依赖由资料服务返回不可用。
func (t *approvalTicket) capacityStore() data.SecretRepo {
	if v, ok := t.approvalViews.(interface{ Repo() data.ViewRepo }); ok {
		return v.Repo().Store
	}
	return data.SecretRepo{}
}

// seatTerms 岗位、工作日、工资组及用工类型均须属于原受理修订。
func (t *approvalTicket) seatTerms(offer int64) data.EntryCapacity {
	d := t.body.Data
	return data.EntryCapacity{Doc: t.owners.docket, Offer: offer, Relation: d.GetRelation(), Position: d.GetPositionKey(), Group: d.GetPayGroup(), Start: d.GetArrivalDate()}
}

// entryExemption 未启用密封安排的旧登记仍按占编处理，不能用缺失或伪造的安排获得豁免。
func (t *approvalTicket) entryExemption() (int64, error) {
	var refs map[string]json.RawMessage
	if json.Unmarshal(t.owners.docket.Form, &refs) != nil {
		return 0, ErrConflict
	}
	raw, ok := refs["offer"]
	if !ok {
		return 0, nil
	}
	// 引用只允许受控登记使用的规范十进制记录号。
	var id string
	if json.Unmarshal(raw, &id) != nil {
		return 0, ErrConflict
	}
	offer, err := per.RecordID(id)
	if err != nil {
		return 0, ErrConflict
	}
	return t.seatTerms(offer).Exemption(t.ctx, t.Tx, t.capacityStore())
}

// approvedEntrySeat 未登记原件保持历史政策；已登记则只凭发单明确选择劳务免占。
func (t *approvalTicket) approvedEntrySeat(q perstore.Lookup) (perstore.SeatProof, error) {
	key := t.body.Data.GetOccupancyKey()
	if t.owners == nil {
		return q.ApprovedSeat(t.ctx, t.Tx.Client(), key)
	}
	id, err := t.entryExemption()
	if err != nil {
		return perstore.SeatProof{}, err
	}
	return q.EntrySeat(t.ctx, t.Tx.Client(), key, id)
}

// prepareExemption 原单办结后尚无工作可计期，须在切换执行状态前按原用途重验。
func (x *localEntry) prepareExemption(cmd int64) error {
	if x.seat.ExemptOffer == 0 {
		return nil
	}
	q := x.seatTerms(x.seat.ExemptOffer)
	bind, err := q.PrepareReason(x.ctx, x.Tx, x.capacityStore(), cmd)
	if err != nil {
		return err
	}
	x.bindExemption = bind
	return nil
}

// exemptAssignment 到岗新建永久号以后才可在该员工名下写入免占说明。
func (x *localEntry) exemptAssignment() error {
	if x.seat.ExemptOffer == 0 {
		return nil
	}
	if x.bindExemption == nil {
		return ErrConflict
	}
	ref, err := x.bindExemption(x.rows.PersonID)
	if err != nil {
		return err
	}
	x.rows.ExemptRef = ref
	return nil
}
