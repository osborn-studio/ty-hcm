// 沿用原任职核准责任，原始来源保持不动，新段只换本次变更的类型和起日。
package perstore

import (
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// RelationBasis 入职和兼岗原件均须验证摘要，后继责任不能借用其他岗位。
func RelationBasis(b *ent.HcmPerBasis, r *ent.HcmPerSegment, p TermProof) ([]byte, string, error) {
	original, err := readPayrollProof(b)
	if err != nil {
		return nil, "", roles.ErrConflict
	}
	e := original.entry
	if p.Target != nil && r.Kind == "PRIMARY" {
		// 换组只采用本次已核准的责任，保留原岗位和编制的归属。
		e = p.Target.EntryProof
	}
	if e.Company != p.Company || e.Position != r.PositionKey || e.Quota != r.QuotaKey || e.PayGroup != r.PayGroup || e.Worksite != r.WorksiteKey {
		return nil, "", roles.ErrConflict
	}
	// 保留原岗位责任，入职回执仅属于原段。
	e.Relation, e.Segment, e.Status = p.Value, r.SegmentNo, ""
	e.Service, e.Authority, e.Org, e.Attendance, e.State, e.Revision, e.Source, e.Version, e.Book, e.Arrival = "", "", "", "", "", "", "", "", "", ""
	p.Service, p.Authority = "PER_RELATION", "LOCAL"
	p.Target = &TransferTarget{EntryProof: e, Occupancy: r.OccupancyKey, SeatExempt: r.SeatExempt, ExemptRef: r.ExemptRef}
	return relationDigest(p)
}

// relationDigest 证据和摘要按同一规范化正文生成。
func relationDigest(p TermProof) ([]byte, string, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, "", err
	}
	spec, err := normalizedSpec(raw)
	if err != nil {
		return nil, "", err
	}
	return spec, digest(spec), nil
}
