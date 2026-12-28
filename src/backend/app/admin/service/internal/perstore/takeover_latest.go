// 换稿接手在同一企业锁内按核准来源查重，不从旧核对记录推导应有候选。
package perstore

import (
	"context"
	"encoding/json"
	"math"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/flow"
)

// nameMember 仅冻结人员引用、根和资料版本，不保存姓名、证件或旧核对意见。
type nameMember struct {
	ID      int64  // 档案号。
	Number  string // 永久人员号。
	Root    string // 归并后的自然人。
	Version int64  // 当前档案版。
}

// nameIdentifier 仅记归属行及版本，不复制标识值。
type nameIdentifier struct {
	ID      int64 // 归属行。
	Person  int64 // 所属档案。
	Version int64 // 归属版次。
}

// takeoverNames 当前完整名单及其核准根据。
type takeoverNames struct {
	Source      string           // 原件摘要。
	Version     int64            // 本次核准版。
	Members     []nameMember     // 按档案号升序。
	Related     []nameMember     `json:",omitempty"` // 同根但未直接命中的档案，只作归属依据。
	Identifiers []nameIdentifier // 候选和归并人的归属依据。
	Stores      []int64          // 当前涉及门店。
	changed     bool             // 与有效核对组不同。
}

// RebuildNames 接手与重送均查全企业原件及归属，不允许用不完整结果重派。
func (s *Takeover) RebuildNames(ctx context.Context, tx *ent.Tx, q Lookup, sum string) ([]*ent.HcmPerPerson, error) {
	source, err := q.loadSource(ctx, tx.Client())
	if err != nil {
		return nil, err
	}
	if source.scope.FileDigest != sum || source.scope.Company != s.Docket.CompanyKey || s.Docket.MatchEpoch >= math.MaxInt32 {
		return nil, flow.ErrConflict
	}
	// 与入职身份核验共用姓名、旧号、核准号及受控标识的判定。
	h, err := source.lookup(ctx, tx.Client())
	if err != nil {
		return nil, err
	}
	// 唯一匹配只免派同名任务，仍须冻结档案、同根归属和办理范围。
	if h.outcome == "UNIQUE" && source.sameVerified(h) && len(s.Names) == 0 {
		return nil, source.freezeNames(ctx, tx, s, h)
	}
	if h.outcome != "NONE" && h.outcome != "CANDIDATES" || len(h.people) > 100 {
		return nil, flow.ErrConflict
	}
	return h.people, source.freezeNames(ctx, tx, s, h)
}

// freezeNames 每个旧号命中都要有可核实档案，候选及其归并人批量读取证件与号码版次。
func (src sourceSnapshot) freezeNames(ctx context.Context, tx *ent.Tx, s *Takeover, h matches) error {
	g := &takeoverNames{Source: src.scope.FileDigest, Version: src.Version}
	people, err := s.nameFamily(ctx, tx, g, h.people)
	if err != nil {
		return err
	}
	// 不允许从部分档案或失联的旧号推断空组。
	for _, v := range h.identifiers {
		if !slices.Contains(people, v.PersonID) {
			return flow.ErrConflict
		}
	}
	set := CandidateScope{Tenant: src.Tenant, Day: src.Day, People: people, InProgress: s.InProgress}
	if err := g.dependencies(ctx, tx, set); err != nil {
		return err
	}
	s.Stores = g.Stores
	return s.bindNames(g, h)
}

// nameFamily 同一企业锁内从匹配档案的根反查所有异名旧档，不扩大实际派发名单。
func (s *Takeover) nameFamily(ctx context.Context, tx *ent.Tx, g *takeoverNames, hits []*ent.HcmPerPerson) ([]int64, error) {
	ids := namePersonIDs(hits)
	// 同一保留人可有多个旧档，当前命中可能是保留人，也可能只是其中一个旧档。
	related := s.relatedKeys(hits)
	if len(related) == 0 {
		return ids, nil
	}
	rows, err := tx.HcmPerPerson.Query().Where(person.TenantID(s.Docket.TenantID), person.PersonKeyIn(related...)).
		Order(ent.Asc(person.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(related) {
		return nil, flow.ErrConflict
	}
	// 只有全部档案可读且根有效时才参与依据签署。
	g.Related, err = s.members(rows)
	return append(ids, namePersonIDs(rows)...), err
}

// namePersonIDs 只将档案编号传给后续门店和归属核实。
func namePersonIDs(rows []*ent.HcmPerPerson) []int64 {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}

// relatedKeys 归并图来自本次全企业身份读取，按当前根取全组并排除已命中档案。
func (s *Takeover) relatedKeys(rows []*ent.HcmPerPerson) []string {
	roots, hits := map[string]bool{}, map[string]bool{}
	for _, p := range rows {
		roots[PolicyPerson(p.PersonKey, s.Aliases)] = true
		hits[p.PersonKey] = true
	}
	var keys []string
	for root := range roots {
		if !hits[root] {
			keys = append(keys, root)
		}
	}
	// 闭环、断链和多级非法归并由接手原有的身份校验拒绝。
	for key, root := range s.Aliases {
		if roots[root] && !hits[key] {
			keys = append(keys, key)
		}
	}
	return keys
}

// dependencies 旧工号按观察日参与匹配，故历史未替换段也保留其版次。
func (g *takeoverNames) dependencies(ctx context.Context, tx *ent.Tx, set CandidateScope) error {
	if len(set.People) == 0 {
		return nil
	}
	if err := set.Load(ctx, tx); err != nil {
		return err
	}
	g.Stores = set.Stores
	// 只读归属引用，身份证件内容不进入接手依据。
	rows, err := tx.HcmPerIdentifier.Query().Where(id.TenantID(set.Tenant), id.PersonIDIn(set.People...), id.ReplacedByIsNil()).
		Select(id.FieldID, id.FieldPersonID, id.FieldVersion).Order(ent.Asc(id.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		g.Identifiers = append(g.Identifiers, nameIdentifier{r.ID, r.PersonID, r.Version})
	}
	return nil
}

// members 直接候选与仅作范围核实的同根档案共用同一身份检查。
func (s *Takeover) members(people []*ent.HcmPerPerson) ([]nameMember, error) {
	var members []nameMember
	for _, p := range people {
		root := PolicyPerson(p.PersonKey, s.Aliases)
		if root == "" || p.Version < 1 || p.PersonNo == "" || p.State == "MERGED" && root == p.PersonKey {
			return nil, flow.ErrConflict
		}
		members = append(members, nameMember{p.ID, p.PersonNo, root, p.Version})
	}
	return members, nil
}

// bindNames 原件查询按人员编号排序，当前代的清单和旧组须逐项核对。
func (s *Takeover) bindNames(group *takeoverNames, h matches) error {
	members, err := s.members(h.people)
	if err != nil {
		return err
	}
	if h.outcome == "UNIQUE" {
		group.Related = append(group.Related, members...)
	} else {
		group.Members = members
	}
	// 不向签署和审计传递实名信息。
	raw, err := json.Marshal(group)
	if err != nil {
		return err
	}
	s.fresh, s.NameBasis = group, digest(raw)
	// 唯一命中没有待核候选不升代；有候选时接手换人必须换核对组，首次派发按档案号和人员号比对冻结组。
	group.changed = !s.sameNames(group.Members) || len(group.Members) > 0 && s.Next.BindingID > 0
	if s.Next.BindingID == 0 && group.changed {
		return flow.ErrConflict
	}
	return nil
}

// sameNames 不把相同数量、不同成员的旧结论当成现行组。组摘要随经办和代次变化，此处只比对冻结成员。
func (s *Takeover) sameNames(members []nameMember) bool {
	return slices.EqualFunc(s.Names, members, func(r *ent.HcmPerReview, m nameMember) bool {
		return *r.CandidateID == m.ID && r.ObjectKey == m.Number
	})
}

// saveNameSet 接手升代后按新代留存有序清单，已核实无人也留证。
func (s *Takeover) saveNameSet(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand) error {
	return s.saveNameSetAt(ctx, tx, cmd, s.Docket.MatchEpoch+1)
}

// saveNameSetAt 首次办理提交时仍停在当前代，证据代次由调用方的已升代原单决定。
func (s *Takeover) saveNameSetAt(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, edition int64) error {
	d, a := s.Docket, s.Officer
	raw, err := json.Marshal(s.fresh)
	if err != nil {
		return err
	}
	return tx.HcmPerEvidence.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).
		SetMemberID(int64(a.MemberID)).SetBindingID(a.BindingID).SetActorKey(a.PersonKey).SetCommandID(cmd.ID).
		SetEventKey("NAME_SET").SetEdition(edition).SetBasis(raw).SetDigest(s.NameBasis).Exec(ctx)
}

// emptyNames 出现过核对任务却没有有效行时，依当前代的原单证据区分缺失和已核实无人。
func (s *Takeover) emptyNames(ctx context.Context, tx *ent.Tx, ids []int64) error {
	d := s.Docket
	row, err := tx.HcmPerEvidence.Query().Where(ev.TenantID(d.TenantID), ev.BookID(d.BookID), ev.RevisionIDIn(ids...), ev.EventKey("NAME_SET"), ev.Edition(d.MatchEpoch)).Only(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return flow.ErrConflict
	}
	if err != nil {
		return err
	}
	var group takeoverNames
	if json.Unmarshal(row.Basis, &group) != nil || len(group.Members) != 0 || group.Source == "" || group.Version <= 0 {
		return flow.ErrConflict
	}
	// 按冻结字段顺序还原摘要，不依赖 JSONB 的键序。
	raw, err := json.Marshal(group)
	if err != nil || digest(raw) != row.Digest {
		return flow.ErrConflict
	}
	return nil
}
