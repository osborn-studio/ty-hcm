// 无图核证只向当前任务出示名册、号码核对结果和雇佣经历，留证引用与展示内容分离。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NameDetail 授权后的单项核对资料。
type NameDetail struct {
	DocumentRequired bool              // 未交新证件，不签发任何打开凭据
	SupplementBasis  string            // 仅本候选获权核对人可见的经办说明
	Files            []per.Original    // 已核原件
	Roster           *NameRosterDetail // 双方无图时的核证内容
}

// NameRosterDetail 只返回当前候选获准核对的最小内容。
type NameRosterDetail struct {
	SubjectPhotoState   string           // 本人有件、从未收取或已清除
	CandidatePhotoState string           // 旧档从未收取或已清除
	Source              string           // 名册来源类别
	SourceRevision      int64            // 名册原修订
	Comparison          string           // 实际比对结果
	History             []NameEmployment // 该候选的工作经历
}

// NameEmployment 候选实际雇佣编号和有效期间。
type NameEmployment struct {
	EmploymentNo string // 雇佣号
	ValidFrom    string // 起日
	ValidUntil   string // 止日
}

// nameFact 依据所在的记录与版本。
type nameFact struct {
	ID      int64 // 记录主键
	Version int64 // 本次读取版
}

// nameArchiveTrace 保留来源与依据版次，不抄录证件号、标记或雇佣号。
type nameArchiveTrace struct {
	Docket      nameFact   // 已办成名册原单
	Revision    int64      // 来源修订
	Source      string     // 来源类型
	Comparison  string     // 本次号码核对结果
	Identifiers []nameFact // 实际参与核对的标识
	Jobs        []nameFact // 采用的工作经历
}

// archiveTrace 展示和凭据引用使用完全相同的已核行。
func (p *NamePhotoProof) archiveTrace(d *ent.HcmPerDocket, query CandidateQuery, markers []*ent.HcmPerIdentifier, jobs []*ent.HcmPerEmployment) {
	p.compareMarkers(query, markers)
	a := nameArchiveTrace{Docket: nameFact{d.ID, d.Version}, Revision: d.RevisionID, Source: d.Kind, Comparison: "UNKNOWN"}
	if p.Marker {
		a.Comparison = "DIFFERENT"
		if p.MarkerMatch {
			a.Comparison = "SAME"
		}
	}
	for _, m := range markers {
		if m.ProofRef != "" && digestOK(m.ValueKey) {
			a.Identifiers = append(a.Identifiers, nameFact{m.ID, m.Version})
		}
	}
	// 仅复制核对所需的工作期间，留证不复制展示值。
	for _, j := range jobs {
		a.Jobs = append(a.Jobs, nameFact{j.ID, j.Version})
		p.history = append(p.history, nameEmployment(j))
	}
	p.Archive = a
}

// nameEmployment 采用原工作日，不按查看人时区换日。
func nameEmployment(j *ent.HcmPerEmployment) NameEmployment {
	v := NameEmployment{EmploymentNo: j.EmploymentNo, ValidFrom: j.ValidFrom.Format(time.DateOnly)}
	if j.ValidUntil != nil {
		v.ValidUntil = j.ValidUntil.Format(time.DateOnly)
	}
	return v
}

// OpenDetail 详情拿到与打开记录相同的内容。空原件本身不能证明核对人看过名册。
func (p NamePacket) OpenDetail(ctx context.Context, tx *ent.Tx) (NameDetail, error) {
	f, err := p.nameBatch(ctx, tx)
	if err == errNameDocumentMissing {
		_, err = p.gapProof(ctx, tx)
		return NameDetail{DocumentRequired: true}, err
	}
	if err != nil {
		return NameDetail{}, err
	}
	if f.roster == nil {
		return NameDetail{Files: f.set.Files}, nil
	}
	return p.openRosterDetail(ctx, tx, f)
}

// openRosterDetail 经办依据和核证资料都取齐才登记已打开。
func (p NamePacket) openRosterDetail(ctx context.Context, tx *ent.Tx, f *viewFrame) (NameDetail, error) {
	text, err := p.supplementText(ctx, tx, f.roster.Supplement)
	if err != nil {
		return NameDetail{}, err
	}
	// 只有取到名册定位和核对项目才登记打开。
	v := f.roster.Proof
	if v.Archive.Revision <= 0 || v.Archive.Source == "" {
		return NameDetail{}, roles.ErrConflict
	}
	detail := NameRosterDetail{SubjectPhotoState: f.roster.State, CandidatePhotoState: f.roster.CandidateState, Source: v.Archive.Source, SourceRevision: v.Archive.Revision, Comparison: v.Archive.Comparison, History: v.history}
	if err = f.openRoster(ctx); err != nil {
		return NameDetail{}, err
	}
	return NameDetail{Files: f.set.Files, Roster: &detail, SupplementBasis: text}, nil
}
