// 同名证据逐件核对已展示的原件，用核查号、组代和实际意见绑定不可变证据。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	emp "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"reflect"
	"slices"
	"time"
)

// NamePacket 只在已锁定业务事务内使用，核看能力由 0021 提供。
type NamePacket struct {
	Query   CandidateQuery `json:"-"` // 由当前来源读出的已核号码条件
	Repo    ViewRepo       // 0021 的实际核看
	Route   per.ViewRoute  // 当前来源
	Command NameCommand    // 整组候选和本项意见
}

// Originals 只返回经当前任务、候选、用途和完整资料权限核准的定位，无件名单须改用详情入口。
func (p NamePacket) Originals(ctx context.Context, tx *ent.Tx) ([]per.Original, error) {
	frame, err := p.nameBatch(ctx, tx)
	if err != nil {
		return nil, err
	}
	if len(frame.set.Files) == 0 {
		return nil, roles.ErrConflict
	}
	return frame.set.Files, nil
}

// viewed 在同一授权下加载全部原件，仍按逐件展示时的摘要验读。
func (p NamePacket) viewed(ctx context.Context, tx *ent.Tx) (*nameViews, error) {
	frame, err := p.nameBatch(ctx, tx)
	if err != nil || frame.digest != p.Command.Check.Set {
		return nil, roles.ErrConflict
	}
	return frame.nameViews(ctx)
}

// nameViews 合并独立核看的新证和旧档，任何一项不足都不允许签署。
func (frame *viewFrame) nameViews(ctx context.Context) (*nameViews, error) {
	var err error
	views := &nameViews{}
	if len(frame.set.Files) > 0 {
		views.Scopes, err = frame.nameHistory(ctx)
		if err != nil {
			return nil, err
		}
	}
	// 有本人新证时仍须单独核对旧档打开凭据。
	if frame.roster != nil {
		scopes, err := frame.rosterHistory(ctx)
		if err != nil {
			return nil, err
		}
		recorded := *frame.roster
		recorded.Proof.history = nil
		views.Scopes = append(views.Scopes, scopes...)
		views.Roster = &recorded
	}
	return views, nil
}

// RequireViewed 与同意守卫相同的事务边界，只允许同名用途。
func (p NamePacket) RequireViewed(ctx context.Context, tx *ent.Tx, v per.ViewRoute) error {
	if v != p.Route {
		return roles.ErrConflict
	}
	_, err := p.viewed(ctx, tx)
	return err
}

// NamePhotoProof 无照片旧档逐人核证的五项依据，全部由当前事务重算。
type NamePhotoProof struct {
	Opening      *nameOpening     `json:",omitempty"` // 采用的名单行与实际办成证据
	Archive      nameArchiveTrace // 旧档取证定位
	history      []NameEmployment // 仅出示给获权者
	Available    bool             // 候选原件仍可核看
	MissingProof bool             // 未收照片或已按规定清除有据
	Marker       bool             // 两方标记齐备且已比对
	MarkerMatch  bool             // 实际比对结果，只有 Marker 成立才适用
	Basis        string           // 旧档依据版本摘要
	Register     bool             // 已有已核名册记录
	History      bool             // 已有工号经历
}

// NamePhotoGroup 冻结组与本事务来源适配器重读的查重条件。
type NamePhotoGroup struct {
	Set   perstore.CandidateSet // 冻结候选组
	Query CandidateQuery        `json:"-"` // 名单行或本人新证的已核标记
}

// NamePhotoProofFor 以冻结候选版本核对现行旧档，不允许把状态变化解释为无图。
func NamePhotoProofFor(ctx context.Context, tx *ent.Tx, g NamePhotoGroup, candidate int64) (NamePhotoProof, error) {
	row, ok := candidateRow(g.Set, candidate)
	if !ok || tx == nil || g.Query.Tenant != g.Set.Tenant {
		return NamePhotoProof{}, roles.ErrConflict
	}
	if row.Photo == "AVAILABLE" {
		return NamePhotoProof{Available: true}, nil
	}
	if row.Photo != "NEVER" && row.Photo != "PURGED" {
		return NamePhotoProof{}, roles.ErrConflict
	}
	// 旧号和现行归属都必须仍是冻结时的版本。
	person, err := tx.HcmPerPerson.Get(ctx, candidate)
	if err != nil || person.TenantID != g.Set.Tenant || person.Version != row.Version || person.PersonKey != row.Person || !nameRootMatches(person, row) {
		return NamePhotoProof{}, roles.ErrConflict
	}
	copies, err := loadNameCopyBatch(ctx, tx, &ent.HcmPerDocket{TenantID: g.Set.Tenant}, []*ent.HcmPerPerson{person})
	if err != nil || copies.state(candidate) != row.Photo {
		return NamePhotoProof{}, roles.ErrConflict
	}
	return g.archiveEvidence(ctx, tx, row, copies)
}

// nameRootMatches 归并后旧档只能使用冻结组指定的根。
func nameRootMatches(person *ent.HcmPerPerson, row perstore.Candidate) bool {
	if person.CanonicalID == nil {
		return row.Root == person.ID
	}
	return row.Root == *person.CanonicalID
}

// archiveEvidence 核准名册、现行标记和实际雇佣分别取证，旧号与当前根一并核对。
func (g NamePhotoGroup) archiveEvidence(ctx context.Context, tx *ent.Tx, row perstore.Candidate, copies *nameCopyBatch) (NamePhotoProof, error) {
	doc := copies.applied[row.ID]
	ids := []int64{row.ID, row.Root}
	now := time.Now().UTC()
	markers, err := tx.HcmPerIdentifier.Query().Where(id.TenantID(g.Set.Tenant), id.PersonIDIn(ids...), id.Kind("VERIFIED"), id.Namespace(g.Query.Document),
		id.ReplacedByIsNil(), id.ValidFromLTE(now), id.Or(id.ValidUntilIsNil(), id.ValidUntilGT(now))).Select(id.FieldID, id.FieldVersion, id.FieldValueKey, id.FieldProofRef).Order(id.ByID()).All(ctx)
	if err != nil {
		return NamePhotoProof{}, err
	}
	// 工号经历只取实际雇佣，登记标识不能顶替。
	jobs, err := tx.HcmPerEmployment.Query().Where(emp.TenantID(g.Set.Tenant), emp.PersonIDIn(ids...), emp.IDIn(historyIDs(row)...), emp.EmploymentNoNEQ(""), emp.ValidFromLTE(now)).
		Select(emp.FieldID, emp.FieldVersion, emp.FieldEmploymentNo, emp.FieldValidFrom, emp.FieldValidUntil).Order(emp.ByID()).All(ctx)
	if err != nil {
		return NamePhotoProof{}, err
	}
	return g.sealArchive(nameArchiveInput{doc, copies.openings[doc.ID], markers, visibleNameJobs(row, jobs), row.History})
}

// nameArchiveInput 本次事务读到的名册事实。
type nameArchiveInput struct {
	doc     *ent.HcmPerDocket       // 原档
	opening nameOpening             // 启用链
	markers []*ent.HcmPerIdentifier // 已核标记
	jobs    []*ent.HcmPerEmployment // 实际工作
	periods []perstore.NamePeriod   // 本人可见的主岗期间
}

// sealArchive 名册、比对结果和工号经历按实际读取的内容冻结。
func (g NamePhotoGroup) sealArchive(in nameArchiveInput) (NamePhotoProof, error) {
	doc, markers, jobs := in.doc, in.markers, in.jobs
	proof := NamePhotoProof{MissingProof: true, Register: doc != nil, History: len(jobs) > 0}
	proof.archiveTrace(doc, g.Query, markers, jobs)
	if v := in.opening; v.Docket > 0 {
		proof.Opening = &v
	}
	raw, err := json.Marshal([]any{doc.ID, doc.Version, doc.RevisionID, doc.Kind, g.Query.Marker, markers, jobs, in.periods})
	if err != nil {
		return NamePhotoProof{}, err
	}
	proof.Basis = sumText(raw)
	return proof, nil
}

// compareMarkers 仅在双方标记均有效时记录一次真实比对，兼容旧证件尾位标记。
func (p *NamePhotoProof) compareMarkers(q CandidateQuery, markers []*ent.HcmPerIdentifier) {
	if !digestOK(q.Marker) || q.Document == "" {
		return
	}
	for _, m := range markers {
		if m.ProofRef != "" && digestOK(m.ValueKey) {
			p.Marker = true
			p.MarkerMatch = p.MarkerMatch || slices.Contains(q.markers(), m.ValueKey)
		}
	}
}

// candidateRow 取冻结组中指定候选，缺失即不能继续。
func candidateRow(s perstore.CandidateSet, candidate int64) (perstore.Candidate, bool) {
	for _, row := range s.Rows {
		if row.ID == candidate {
			return row, true
		}
	}
	return perstore.Candidate{}, false
}

// expected 已看本人新证和旧档才计算意见依据，回退不覆盖服务器重算事实。
func (p NamePacket) expected(ctx context.Context, tx *ent.Tx) (NameEvidence, error) {
	k := p.Command
	c, s := k.Check, k.Set
	c.Proof = 0
	c.Viewed, c.Allowed, c.NewID = c.Verdict != "SUPPLEMENT", true, c.Verdict != "SUPPLEMENT"
	c.MissingProof, c.Register, c.Marker, c.History = false, false, false, false
	proof, err := NamePhotoProofFor(ctx, tx, NamePhotoGroup{Set: s, Query: p.Query}, c.Candidate)
	if err != nil {
		return NameEvidence{}, err
	}
	if !proof.Available {
		c.MissingProof, c.Register, c.Marker, c.History = proof.MissingProof, proof.Register, proof.Marker, proof.History
	}
	return NameEvidence{Check: c, Tenant: s.Tenant, Book: s.Book, Revision: s.Revision, Review: k.Review, Generation: k.Generation, Candidate: c.Candidate,
		Version: c.Version, Epoch: s.Epoch, Digest: c.Set}, nil
}

// nameViews 签署的范围及无图名册逐项依据。
type nameViews struct {
	Scopes []string        // 打开时的范围
	Roster *nameRosterView // 可追溯的名册和比对引用
}

// nameSeal 证据正文保存证明摘要与核对依据，不复写姓名或号码。
type nameSeal struct {
	Gap       *NamePhotoProof `json:"gap,omitempty"`    // 待补证仅冻结缺件事实，绝不记为已查看
	Roster    *nameRosterView `json:"roster,omitempty"` // 无图核证的原始引用
	Review    int64           // 核查
	Candidate int64           // 原档
	Version   int64           // 原档版
	Digest    string          // 当前核查的完整依据
}

// seal 按已经闭合的每份展示、实际人和当前意见形成受控证据。
func (p NamePacket) seal(ctx context.Context, tx *ent.Tx) (nameSeal, error) {
	v, err := p.expected(ctx, tx)
	if err != nil {
		return nameSeal{}, err
	}
	if v.Check.Verdict == "SUPPLEMENT" {
		return p.gapSeal(ctx, tx, v)
	}
	// 只有同人和异人结论可以记入实际核看证明。
	scopes, err := p.viewed(ctx, tx)
	if err != nil {
		return nameSeal{}, err
	}
	raw, err := json.Marshal([]any{p.Route, p.Command.Command, p.Command.Expected, v, scopes})
	if err != nil {
		return nameSeal{}, err
	}
	return nameSeal{Review: v.Review, Candidate: v.Candidate, Version: v.Version, Digest: sumText(raw), Roster: scopes.Roster}, nil
}

// Stamp 同一已核命令、实际人、修订和原档只能留下对应本次展示的证明。
func (p NamePacket) Stamp(ctx context.Context, tx *ent.Tx) (int64, error) {
	seal, err := p.seal(ctx, tx)
	if err != nil {
		return 0, err
	}
	raw, err := json.Marshal(seal)
	if err != nil {
		return 0, err
	}
	k, v, g := p.Command, p.Route, p.Command.Check.Grant
	// 保存真实身份，证据编号由数据库分配，不能从请求体指定。
	b := tx.HcmPerEvidence.Create().SetTenantID(v.Tenant).SetBookID(v.Book).SetRevisionID(v.Revision).SetCommandID(k.Command).
		SetMemberID(g.Member).SetBindingID(g.Binding).SetActorKey(g.Actor).SetReasonRef(k.Check.Reason).
		SetEdition(int64(v.Generation)).SetEventKey(fmt.Sprintf("name/%d/%d", k.Review, k.Command)).SetBasis(raw).SetDigest(seal.Digest)
	if g.Principal != "" {
		b.SetPrincipalKey(g.Principal)
	}
	row, err := b.Save(ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

// ProofFor reviewProofScope 已比对同修订同人，在这里再核对原件版本、候选、完整同名组和意见。
func (p NamePacket) ProofFor(ctx context.Context, tx *ent.Tx, v NameEvidence) error {
	id := v.Proof
	if id <= 0 || id != v.Check.Proof {
		return roles.ErrConflict
	}
	want, err := p.expected(ctx, tx)
	if err != nil || !p.sameEvidence(v, want) {
		return roles.ErrConflict
	}
	seal, err := p.seal(ctx, tx)
	if err != nil {
		return err
	}
	return p.savedSeal(ctx, tx, nameSealCheck{evidence: v, id: id, seal: seal})
}

// nameSealCheck 本次回读证据的定位与预期摘要。
type nameSealCheck struct {
	evidence NameEvidence // 当前意见证据
	id       int64        // 证据号
	seal     nameSeal     // 预期签署
}

// savedSeal 只按本次真实命令、版本与摘要回读并逐字段比对证据。
func (p NamePacket) savedSeal(ctx context.Context, tx *ent.Tx, in nameSealCheck) error {
	k, v := p.Command, in.evidence
	row, err := tx.HcmPerEvidence.Query().Where(e.ID(in.id), e.TenantID(v.Tenant), e.BookID(v.Book), e.RevisionID(v.Revision),
		e.CommandID(k.Command), e.Edition(int64(v.Generation)), e.ReasonRef(k.Check.Reason), e.EventKey(fmt.Sprintf("name/%d/%d", k.Review, k.Command)),
		e.Digest(in.seal.Digest)).Only(ctx)
	var saved nameSeal
	// JSONB 读取时可能调整属性顺序，逐字段比对。
	if err != nil || json.Unmarshal(row.Basis, &saved) != nil || !reflect.DeepEqual(saved, in.seal) {
		return roles.ErrConflict
	}
	return nil
}

// sameEvidence 证据号是留证后才取得的数据库主键，不参与原始意见摘要。
func (p NamePacket) sameEvidence(v, want NameEvidence) bool {
	v.Proof, v.Check.Proof = 0, 0
	return reflect.DeepEqual(v, want)
}

// historyIDs 仅取已授权工作，详情明确传入空期间时不能回退。
func historyIDs(row perstore.Candidate) []int64 {
	if row.History == nil {
		return row.Works
	}
	var ids []int64
	for _, v := range row.History {
		ids = append(ids, v.Work)
	}
	return ids
}

// visibleNameJobs 展示、判据、签署及打开记录统一采用授权区间。
func visibleNameJobs(row perstore.Candidate, jobs []*ent.HcmPerEmployment) []*ent.HcmPerEmployment {
	if row.History == nil {
		return jobs
	}
	byID := map[int64]*ent.HcmPerEmployment{}
	for _, j := range jobs {
		byID[j.ID] = j
	}
	// 本次展示与证据都只消费授权交集。
	var out []*ent.HcmPerEmployment
	for _, p := range row.History {
		j := byID[p.Work]
		if j == nil {
			continue
		}
		if v := nameJobPeriod(j, p); v != nil {
			out = append(out, v)
		}
	}
	return out
}

// nameJobPeriod 只投影本段有权看到的日期，不能透出更早的入职日。
func nameJobPeriod(j *ent.HcmPerEmployment, p perstore.NamePeriod) *ent.HcmPerEmployment {
	v := *j
	from, err := time.Parse(time.DateOnly, p.From)
	if err != nil || from.Before(j.ValidFrom) {
		return nil
	}
	v.ValidFrom = from
	if p.Until != "" {
		end, err := time.Parse(time.DateOnly, p.Until)
		if err != nil || !end.After(from) || j.ValidUntil != nil && end.After(*j.ValidUntil) {
			return nil
		}
		v.ValidUntil = &end
	}
	return &v
}
