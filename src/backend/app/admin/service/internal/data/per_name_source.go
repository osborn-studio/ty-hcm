// 同名核对按核对行定位来源原单，候选重建、整组摘要和可看原件由来源适配器提供。
package data

import (
	"context"
	"slices"
	"sync"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NameSourceInput 来源适配器单次调用的受控输入，来源不能从页面取得。
type NameSourceInput struct {
	Review  *ent.HcmPerReview // 当前同名核对行
	Docket  *ent.HcmPerDocket // 核对行所属的来源原单
	Store   SecretRepo        // 本企业资料仓储
	At      time.Time         // 本次服务时刻
	Command NameCommand       // 取原件时的当前核对命令
}

// NameSource 为共用入口提供来源原单的候选重建、整组摘要和可看原件清单。
type NameSource interface {
	// Query 从来源当前密封资料重建受控查重条件。
	Query(ctx context.Context, tx *ent.Tx, in NameSourceInput) (CandidateQuery, error)
	// Candidates 按给定条件重建候选全集与整组摘要，绑定来源现行办理身份。
	Candidates(ctx context.Context, tx *ent.Tx, in NameSourceInput, q CandidateQuery) (perstore.CandidateSet, error)
	// Originals 返回本任务经核准可见的本人新证与候选独立副本。
	Originals(ctx context.Context, tx *ent.Tx, in NameSourceInput, v per.ViewRoute) ([]per.Original, error)
}

// nameSources 按来源原单类别登记，入职办理 ENTRY 为内置来源。
var nameSources = map[string]NameSource{"ENTRY": entryNameSource{}}

// nameSourceMu 保护注册表，使测试和其他模块可在初始化阶段登记来源。
var nameSourceMu sync.RWMutex

// RegisterNameSource 登记一种同名核对来源，同一类别不得重复注册。
func RegisterNameSource(kind string, src NameSource) error {
	if kind == "" || src == nil || len(kind) > 24 {
		return roles.ErrInvalid
	}
	nameSourceMu.Lock()
	defer nameSourceMu.Unlock()
	if _, ok := nameSources[kind]; ok {
		return roles.ErrConflict
	}
	nameSources[kind] = src
	return nil
}

// NameSourceForReview 按核对行定位唯一来源原单，再按原单类别取适配器。
func NameSourceForReview(ctx context.Context, db *ent.Client, r *ent.HcmPerReview) (NameSource, *ent.HcmPerDocket, error) {
	if db == nil || r == nil || r.TenantID <= 0 || r.BookID <= 0 || r.RevisionID <= 0 {
		return nil, nil, roles.ErrInvalid
	}
	rows, err := db.HcmPerDocket.Query().Where(d.TenantID(r.TenantID), d.BookID(r.BookID), d.RevisionID(r.RevisionID)).
		Order(ent.Asc(d.FieldID)).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	return selectNameSource(rows)
}

// selectNameSource 只在已注册类别的原单中选唯一一张，歧义或缺失都拒绝。
func selectNameSource(rows []*ent.HcmPerDocket) (NameSource, *ent.HcmPerDocket, error) {
	var src NameSource
	var out *ent.HcmPerDocket
	for _, row := range rows {
		// 每种来源类别由对应模块注册，未注册原单不参与选择。
		nameSourceMu.RLock()
		found, ok := nameSources[row.Kind]
		nameSourceMu.RUnlock()
		if !ok {
			continue
		}
		// 同一修订出现两张已注册来源原单即拒绝，避免任选。
		if src != nil {
			return nil, nil, roles.ErrConflict
		}
		src, out = found, row
	}
	if src == nil {
		return nil, nil, roles.ErrConflict
	}
	return src, out, nil
}

// entryNameSource 入职办理来源：候选取自本单密封姓名证件，原件为本人新证和候选副本。
type entryNameSource struct{}

// Query 只从本单已核姓名和证件密文复算查重条件。
func (entryNameSource) Query(ctx context.Context, tx *ent.Tx, in NameSourceInput) (CandidateQuery, error) {
	if in.Store.Keys == nil || in.Docket == nil {
		return CandidateQuery{}, roles.ErrConflict
	}
	return in.Store.EntryCandidate(ctx, tx, in.Docket)
}

// Candidates 同一次锁内查重后按现任经办和历次经办重建整组摘要。
func (entryNameSource) Candidates(ctx context.Context, tx *ent.Tx, in NameSourceInput, q CandidateQuery) (perstore.CandidateSet, error) {
	if in.Docket == nil {
		return perstore.CandidateSet{}, roles.ErrConflict
	}
	cands, err := LockCandidates(ctx, tx, q)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	if err = markNamePhotos(ctx, tx, in.Docket, cands); err != nil {
		return perstore.CandidateSet{}, err
	}
	// 本次详情重读企业归并关系，不继承派发时的身份。
	aliases, err := tenantAliases(ctx, tx, in.Docket.TenantID)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	return entryNameSet(ctx, tx, entrySetInput{Docket: in.Docket, Aliases: aliases, Cands: cands, At: in.At})
}

// markNamePhotos 候选仍有可复制的已办成旧件时，摘要按可核看照片状态冻结。
func markNamePhotos(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, cands []perstore.Candidate) error {
	if d == nil || len(cands) == 0 {
		return nil
	}
	// 一次取齐候选并装载旧件状态，避免逐人查询。
	people, err := namePhotoPeople(ctx, tx, d, cands)
	if err != nil {
		return err
	}
	copies, err := loadNameCopyBatch(ctx, tx, d, people)
	if err != nil {
		return err
	}
	markDispatchPhotos(cands, copies)
	return nil
}

// namePhotoPeople 一次取回整组候选人员，缺失即拒绝冻结摘要。
func namePhotoPeople(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, cands []perstore.Candidate) ([]*ent.HcmPerPerson, error) {
	ids := make([]int64, 0, len(cands))
	for _, c := range cands {
		ids = append(ids, c.ID)
	}
	people, err := tx.HcmPerPerson.Query().Where(p.TenantID(d.TenantID), p.IDIn(ids...)).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil || len(people) != len(ids) {
		return nil, roles.ErrConflict
	}
	return people, nil
}

// Originals 只取本修订新证和当前候选的独立副本，不借用他人或其他用途原件。
func (entryNameSource) Originals(ctx context.Context, tx *ent.Tx, in NameSourceInput, v per.ViewRoute) ([]per.Original, error) {
	k, d := in.Command, in.Docket
	if in.Review == nil || d == nil || d.MatchEpoch != k.Set.Epoch || d.OwnerEpoch != v.OwnerEpoch || d.BasisDigest != k.Set.Basis {
		return nil, roles.ErrConflict
	}
	// 新证必须是审批所认的完整组合，候选副本不在审批必看件中。
	fresh, err := DocketOriginals(d)
	if err != nil {
		return nil, err
	}
	state := candidatePhotoState(k.Set, k.Check.Candidate)
	if state == "NEVER" || state == "PURGED" {
		return fresh.Files, nil
	}
	original, err := k.candidateFile(ctx, tx, v)
	if err != nil {
		return nil, err
	}
	return separateNameFiles(fresh, original)
}

// entrySetInput 入职来源重建整组摘要的输入。
type entrySetInput struct {
	Aliases map[string]string    // 本次锁内核准的归并关系
	Docket  *ent.HcmPerDocket    // 来源原单
	Cands   []perstore.Candidate // 已锁定的候选全集
	At      time.Time            // 本次服务时刻
}

// entryNameSet 入职来源的摘要包含候选现行工作、现任及历任经办和归并链。
func entryNameSet(ctx context.Context, tx *ent.Tx, in entrySetInput) (perstore.CandidateSet, error) {
	d := in.Docket
	if d == nil {
		return perstore.CandidateSet{}, roles.ErrConflict
	}
	// 现行工作与归并链都来自同一锁内快照。
	q := ProfileWorkQuery{Tenant: d.TenantID, At: in.At}
	if err := q.nameWorks(ctx, tx, in.Cands); err != nil {
		return perstore.CandidateSet{}, err
	}
	handlers, err := entryNameHandlers(ctx, tx, d)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	return buildEntryNameSet(d, in.Cands, handlers, in.Aliases), nil
}

// buildEntryNameSet 组摘要绑定本单主体、整条经办链和全部候选根。
func buildEntryNameSet(d *ent.HcmPerDocket, cands []perstore.Candidate, handlers []string, aliases map[string]string) perstore.CandidateSet {
	set := perstore.CandidateSet{Tenant: d.TenantID, Book: d.BookID, Revision: d.RevisionID, Binding: d.OwnerBindingID,
		Epoch: d.MatchEpoch, Basis: d.BasisDigest, Subject: d.SubjectKey, Handlers: handlers, Rows: cands}
	keys := append([]string{d.SubjectKey}, handlers...)
	for _, v := range cands {
		keys = append(keys, v.Person, v.Owner)
	}
	set.Aliases = takeoverAliases(keys, aliases)
	return set
}

// entryNameHandlers 取锁内现任与历次经办，排除核对自己提交或经办的单据。
func entryNameHandlers(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) ([]string, error) {
	parties, err := perstore.LoadParties(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	// 当前办理权也必须在回避链内，防止已知绑定缺失时漏排。
	b, err := tx.HcmPersonBinding.Get(ctx, d.OwnerBindingID)
	if err != nil || b.PersonKey == "" {
		return nil, roles.ErrConflict
	}
	handlers := append(slices.Clone(parties.Handlers), b.PersonKey)
	slices.Sort(handlers)
	return slices.Compact(handlers), nil
}

// NameViewGranter 可选的来源授权能力，非入职来源必须独立核准本次请求。
type NameViewGranter interface {
	NameViewGrant(ctx context.Context, tx *ent.Tx, in NameSourceInput, route per.ViewRoute) (per.ViewGrant, error)
}

// SourceGrant 核验来源真实定位和授权返回的整条路径，不允许跨任务复用。
func (in NameSourceInput) SourceGrant(ctx context.Context, tx *ent.Tx, src NameSource, v per.ViewRoute) (per.ViewGrant, error) {
	a, ok := src.(NameViewGranter)
	k := in.Command
	if !ok || tx == nil || !in.matchesRoute(v) {
		return per.ViewGrant{}, roles.ErrForbidden
	}
	g, err := a.NameViewGrant(ctx, tx, in, v)
	// 同一实际人、办理来源和冻结组才可交给公共核看及池行检查。
	if err != nil || !g.Valid(v) || g.Member != k.Check.Grant.Member || g.Source != k.Check.Grant.Authority || g.Group != k.Set.Digest() {
		return per.ViewGrant{}, roles.ErrForbidden
	}
	return g, nil
}

// matchesRoute 只允许当前登录和来源原单本代的核对请求。
func (in NameSourceInput) matchesRoute(v per.ViewRoute) bool {
	d := in.Docket
	return d != nil && in.Review != nil && v.Purpose == "NAME" && d.CaseID == v.Case && d.TenantID == v.Tenant && d.BookID == v.Book &&
		d.RevisionID == v.Revision && d.OwnerEpoch == v.OwnerEpoch && in.Review.ID == v.Review && v.User == int64(in.Store.Session.UserID)
}
