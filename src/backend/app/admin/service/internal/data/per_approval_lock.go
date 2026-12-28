// 人事审批与确认复用同一锁序。发现阶段只查关联键，取企业锁后重建集合，不能逐行补锁。
package data

import (
	"context"
	"errors"
	"math"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	t "go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
)

// PERApprovalScope 只接受当次选账下的原单。关联账套仅用于查键与并发保护，不授予读取权。
type PERApprovalScope struct {
	Pair        [2]string     // 合拆首次建单按双方永久号预锁相关账号。
	moveJob     string        // 直接办理只用真实雇佣号查键，不虚构外部核准来源。
	Tenant      int64         // 已登录企业。
	Book        int64         // 当前获准账套。
	Case        int64         // 操作原单。
	Reissue     bool          // 重开须连同原单已经到期的账号一起发现。
	Takeover    uint32        // 仅接手命令指定的同企业成员，资格在锁内重验。
	Source      PERTermSource // 新建异动的核准来源。
	jobs        []string      // 需要核验的原雇佣。
	numbers     []string      // 身份纠错涉及的双方。
	employments []int64       // 有权限清退可能的雇佣。
	members     []uint32      // 授权、委托及直接分配的成员。
	cases       []int64       // 同一根下实际相关的原单。
	revisions   []int64       // 当前和历次冻结依据。
	reviews     []int64       // 本单及关联改期的核对。
	bindings    []int64       // 受理及审批各方的真实绑定。
	versions    [][2]int64    // 原经办、候选及委托绑定的主键与版本。
	people      []int64       // 涉及的档案。
	units       []uint32      // 原店与接收店。
}

// Related 按当前修订、接手记录和委托定位账号，返回顺序仅按关联键，不依赖 SQL 默认顺序。
func (s *PERApprovalScope) Related(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
	*s = PERApprovalScope{Tenant: s.Tenant, Book: s.Book, Case: s.Case, Pair: s.Pair, Source: s.Source, Takeover: s.Takeover, Reissue: s.Reissue, moveJob: s.moveJob}
	// 接手候选须先锁其成员所指的真实账号。
	if s.Takeover != 0 {
		s.members = append(s.members, s.Takeover)
	}
	if err := s.discover(ctx, tx); err != nil {
		return nil, err
	}
	if err := s.termAccounts(ctx, tx); err != nil {
		return nil, err
	}
	ids, err := s.accounts(ctx, tx)
	if err != nil || len(s.cases) == 0 {
		return ids, err
	}
	return entryAccounts(ctx, tx, s, ids)
}

// discover 原单形成前只查受控来源，形成后按修订、待办与真实委托取得关联。
func (s *PERApprovalScope) discover(ctx context.Context, tx *ent.Tx) error {
	if s.pendingKeys() {
		return nil
	}
	if s.Case == 0 {
		return s.discoverTermSource(ctx, tx)
	}
	s.cases = []int64{s.Case}
	// 从登记反查正式工作与责任人，已建单后不再采用入参工作号。
	if err := s.dockets(ctx, tx); err != nil {
		return err
	}
	// 登记后追加原提交与历次经办，防止只锁本次发起人。
	if err := s.owners(ctx, tx); err != nil {
		return err
	}
	if err := s.participantKeys(ctx, tx); err != nil {
		return err
	}
	return s.assignees(ctx, tx)
}

// pendingKeys 新单尚未生成时只按入参定位。合拆用双方永久号，直接办理用工作号。
func (s *PERApprovalScope) pendingKeys() bool {
	if s.Case == 0 && s.Pair[0] != "" {
		s.numbers = append(s.numbers, s.Pair[:]...)
		return true
	}
	if s.moveJob != "" {
		s.jobs = []string{s.moveJob}
		return true
	}
	return false
}

// accounts 仅读取由同一企业真实业务行引用的绑定，不允许界面指定账号。
func (s *PERApprovalScope) accounts(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
	rows, err := tx.HcmPersonBinding.Query().Where(b.IDIn(s.bindings...)).Order(ent.Asc(b.FieldID)).Select(b.FieldID, b.FieldUserID, b.FieldVersion).All(ctx)
	if err != nil {
		return nil, err
	}
	// 保留绑定版本，账号集合本身不反映同人换绑。
	users := make([]uint32, 0, len(rows))
	for _, row := range rows {
		if row.UserID < 1 || row.UserID > math.MaxUint32 {
			return nil, errors.New("原单账号标识无效")
		}
		s.versions = append(s.versions, [2]int64{row.ID, row.Version})
		users = append(users, uint32(row.UserID))
	}
	return s.addMembers(ctx, tx, users)
}

// dockets 先查本账真实根，再按企业查同根关联，旧稿尚无办理登记时保留原单键。
func (s *PERApprovalScope) dockets(ctx context.Context, tx *ent.Tx) error {
	root, err := tx.HcmPerDocket.Query().Where(d.TenantID(s.Tenant), d.BookID(s.Book), d.CaseID(s.Case)).Select(d.FieldRootCaseID).Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// 同一根的关联改动和原单即使分属不同账套也只能按主键顺序取锁。
	rows, err := tx.HcmPerDocket.Query().Where(d.TenantID(s.Tenant), d.RootCaseID(root.RootCaseID)).Order(ent.Asc(d.FieldID)).
		Select(d.FieldOwnerBindingID, d.FieldPersonID, d.FieldOrgID, d.FieldOtherOrgID, d.FieldCaseID).All(ctx)
	if err != nil {
		return err
	}
	// 固定同组根和镜像的顺序，以便锁后整组比较。
	s.cases = append(s.cases, root.RootCaseID)
	for _, row := range rows {
		s.addDocket(row)
	}
	slices.Sort(s.cases)
	s.cases = slices.Compact(s.cases)
	return nil
}

// addDocket 尚未建档的原单也要包含公司和门店依赖。
func (s *PERApprovalScope) addDocket(row *ent.HcmPerDocket) {
	s.cases = append(s.cases, row.CaseID)
	s.bindings = append(s.bindings, row.OwnerBindingID)
	if row.PersonID != nil {
		s.people = append(s.people, *row.PersonID)
	}
	s.units = append(s.units, uint32(row.OrgID))
	if row.OtherOrgID != nil {
		s.units = append(s.units, uint32(*row.OtherOrgID))
	}
}

// owners 当前账套可见的原单及已核实同根原单的历次经办和提交绑定。
func (s *PERApprovalScope) owners(ctx context.Context, tx *ent.Tx) error {
	q := tx.HcmRevision.Query().Where(r.TenantID(s.Tenant), r.CaseIDIn(s.cases...))
	if len(s.cases) == 1 {
		q.Where(r.BookID(s.Book))
	}
	rows, err := q.Select(r.FieldID, r.FieldPayload, r.FieldOwnerBindingID, r.FieldSubmitterBindingID).Order(ent.Asc(r.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		// 冻结后的提交人可能已经与当前经办分离。
		s.revisionKeys(row.Payload)
		s.revisions = append(s.revisions, row.ID)
		s.bindings = append(s.bindings, row.OwnerBindingID)
		if row.SubmitterBindingID != nil {
			s.bindings = append(s.bindings, *row.SubmitterBindingID)
		}
	}
	return nil
}

// assignees 先批量取任务，再一次查全部委托，不逐任务查询。
func (s *PERApprovalScope) assignees(ctx context.Context, tx *ent.Tx) error {
	tasks, err := tx.HcmTask.Query().Where(t.TenantID(s.Tenant), t.RevisionIDIn(s.revisions...)).Order(ent.Asc(t.FieldID)).
		Select(t.FieldAssigneeBindingID, t.FieldDelegationID).All(ctx)
	if err != nil {
		return err
	}
	// 待办可为空池，只有实际存在的绑定进入账号集合。
	var refs []int64
	for _, row := range tasks {
		if row.AssigneeBindingID != nil {
			s.bindings = append(s.bindings, *row.AssigneeBindingID)
		}
		if row.DelegationID != nil {
			refs = append(refs, *row.DelegationID)
		}
	}
	// 委托人和实际办理人都要按平台账号序列取锁。
	rows, err := tx.HcmDelegation.Query().Where(g.TenantID(s.Tenant), g.IDIn(refs...)).Order(ent.Asc(g.FieldID)).Select(g.FieldPrincipalBindingID, g.FieldDelegateBindingID).All(ctx)
	for _, row := range rows {
		s.bindings = append(s.bindings, row.PrincipalBindingID, row.DelegateBindingID)
	}
	return err
}

// SameKeys 两次发现的依赖及绑定代次都必须一致。每轮从空切片开始，不覆盖上一轮快照。
func (s *PERApprovalScope) SameKeys(other PERApprovalScope) bool {
	return slices.Equal(s.reviews, other.reviews) && slices.Equal(s.versions, other.versions) && slices.Equal(s.bindings, other.bindings) &&
		slices.Equal(s.cases, other.cases) && slices.Equal(s.revisions, other.revisions) &&
		slices.Equal(s.people, other.people) && slices.Equal(s.units, other.units) && slices.Equal(s.members, other.members) && slices.Equal(s.employments, other.employments)
}
