// 启用名单的同名核对来源：按原名单姓名证件重建候选，交共用任务入口核对。
package data

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// openingNameSource 由来源原单类别 REVIEW 定位，供同名任务、原件和结论共用。
type openingNameSource struct{}

// OpeningNameCall 启用名单同名操作的受控入参，来源只读原单不复写请求。
type OpeningNameCall struct {
	Context context.Context   // 请求上下文
	Tx      *ent.Tx           // 当前事务
	Repo    SecretRepo        // 本企业资料仓储
	Docket  *ent.HcmPerDocket // REVIEW 原单
	At      time.Time         // 锁内办理时刻
}

// openingNameWork 一次装载的候选全集、人员行和可复制的候选原件。
type openingNameWork struct {
	set    perstore.CandidateSet // 整组候选摘要
	people []*ent.HcmPerPerson   // 本次候选人员
	copies *nameCopyBatch        // 候选可用原件
}

// OpeningNameState 启用核对读取的候选、回避人员与逐人证明。
type OpeningNameState struct {
	Names      perstore.OpeningNames // 逐人结论摘要
	Candidates []string              // 本次同名候选根
	Handlers   []string              // 经办及历次参与人
	Members    []string              // 本人及已合并别名
}

// openingNamePublish 本轮提交写入的候选行、任务池和经办身份。
type openingNamePublish struct {
	call    OpeningNameCall
	command int64
	digest  string
	actor   string
	state   string
	work    openingNameWork
	sources []perstore.NameSource
}

// openingGrantBuilder 单次原件查看授权所需的原单、核对行和查看人。
type openingGrantBuilder struct {
	ctx   context.Context
	tx    *ent.Tx
	in    NameSourceInput
	route per.ViewRoute
}

// openingGrantTarget 已完成业务、组摘要、回避和授权核实的查看目标。
type openingGrantTarget struct {
	row           *ent.HcmPerReview
	pool          *ent.HcmPerTaskPool
	group         string
	direct        *ent.HcmDirectGrant
	grantID       int64
	qualification int64
}

// init 在共用来源表登记启用名单，不覆盖入职内置来源。
func init() {
	if err := RegisterNameSource("REVIEW", openingNameSource{}); err != nil {
		panic(err)
	}
}

// Query 只从原单密封名单读取姓名、证件和受控标记。
func (openingNameSource) Query(ctx context.Context, tx *ent.Tx, in NameSourceInput) (CandidateQuery, error) {
	if tx == nil || in.Docket == nil || in.Store.Keys == nil {
		return CandidateQuery{}, roles.ErrConflict
	}
	call := OpeningNameCall{Context: ctx, Tx: tx, Repo: in.Store, Docket: in.Docket, At: in.At}
	return call.query()
}

// Candidates 同一次锁内重建候选全集，供任务明细和结论回读共用。
func (openingNameSource) Candidates(ctx context.Context, tx *ent.Tx, in NameSourceInput, q CandidateQuery) (perstore.CandidateSet, error) {
	call := OpeningNameCall{Context: ctx, Tx: tx, Repo: in.Store, Docket: in.Docket, At: in.At}
	work, err := call.work(q)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	return work.set, nil
}

// Originals 只返回本任务候选的独立副本，不借用旧图或别单原件。
func (openingNameSource) Originals(ctx context.Context, tx *ent.Tx, in NameSourceInput, v per.ViewRoute) ([]per.Original, error) {
	k, d := in.Command, in.Docket
	if in.Review == nil || d == nil || d.MatchEpoch != k.Set.Epoch || d.OwnerEpoch != v.OwnerEpoch || d.BasisDigest != k.Set.Basis {
		return nil, roles.ErrConflict
	}
	// 候选独立副本按本任务用途复制，原件必须仍开放可读。
	file, err := k.candidateFile(ctx, tx, v)
	if err != nil {
		return nil, err
	}
	return []per.Original{file}, nil
}

// DispatchOpeningNames 提交时一次冻结同名候选并派给合格核对人。
func DispatchOpeningNames(call OpeningNameCall, command int64) error {
	if !call.valid() || command <= 0 {
		return roles.ErrInvalid
	}
	query, err := call.query()
	if err != nil {
		return err
	}
	work, err := call.work(query)
	if err != nil || len(work.people) == 0 {
		return err
	}
	// 先按全组候选和原经办范围选来源，再统一写核查和任务池。
	sources, err := call.sources(work.set)
	if err != nil {
		return err
	}
	return call.publish(command, work, sources)
}

// OpeningNameStateFor 核对时重读候选和同代结论，未完成或同人结论不放行。
func OpeningNameStateFor(call OpeningNameCall) (OpeningNameState, error) {
	if !call.valid() {
		return OpeningNameState{}, roles.ErrInvalid
	}
	query, err := call.query()
	if err != nil {
		return OpeningNameState{}, err
	}
	work, err := call.work(query)
	if err != nil {
		return OpeningNameState{}, err
	}
	// 评审组装同一候选摘要、回避范围与逐人证据。
	names, err := call.namesFor(work)
	if err != nil {
		return OpeningNameState{}, err
	}
	members, err := openingMemberKeys(call.Context, call.Tx, call.Docket.TenantID, call.Docket.SubjectKey)
	if err != nil {
		return OpeningNameState{}, err
	}
	return OpeningNameState{Names: names, Candidates: openingRoots(work.set), Handlers: work.set.Handlers, Members: members}, nil
}

// valid 拒绝缺少事务、密钥、原单或时刻的来源调用。
func (c OpeningNameCall) valid() bool {
	return c.Context != nil && c.Tx != nil && c.Repo.Keys != nil && c.Docket != nil && !c.At.IsZero()
}

// query 从原单密封名单重建查重条件，禁止从页面自报标记。
func (c OpeningNameCall) query() (CandidateQuery, error) {
	raw, err := c.raw()
	if err != nil {
		return CandidateQuery{}, err
	}
	defer clear(raw)
	// 原名单按已核准的启用模板复读第一行，只用姓名与证件两项。
	rows, err := perfile.OpeningLayout.Check(raw)
	if err != nil || len(rows) == 0 {
		return CandidateQuery{}, roles.ErrConflict
	}
	name, kind, number := openingRowFields(rows[0].Values)
	// 标记域与资料现行值一致，缺姓名或证件不得继续查人。
	marker, err := c.Repo.Keys.DocumentMarker(kind, []byte(number))
	if err != nil || name == "" || marker == "" {
		return CandidateQuery{}, roles.ErrConflict
	}
	return CandidateQuery{Tenant: c.Docket.TenantID, Name: name, Document: kind, Marker: marker}, nil
}

// openingRowFields 取名单第一行的姓名、证件类别和号码。
func openingRowFields(values map[string]string) (string, string, string) {
	return values["姓名"], openingNameDoc(values["证件类型"]), values["证件号码"]
}

// raw 用提交时的用途和原单回读加密名单，不绕过保留期限。
func (c OpeningNameCall) raw() ([]byte, error) {
	line, err := c.Tx.HcmPerImportLine.Query().Where(l.TenantID(c.Docket.TenantID), l.BookID(c.Docket.BookID),
		l.RevisionID(c.Docket.RevisionID)).Order(ent.Asc(l.FieldRowNo)).First(c.Context)
	if err != nil || line.CommandID == nil || line.CaseID == nil {
		return nil, roles.ErrConflict
	}
	var frozen struct {
		Ref SecretRef // 加密原件引用，沿用原单字段名
	}
	if json.Unmarshal(c.Docket.Form, &frozen) != nil {
		return nil, roles.ErrConflict
	}
	// 保留期限按提交用途复核后再交给模板读取。
	use := SecretUse{Tenant: c.Docket.TenantID, Book: c.Docket.BookID, Command: *line.CommandID, Case: c.Docket.CaseID,
		Subject: c.Docket.SubjectKey, Company: line.CompanyKey, Scope: fmt.Sprintf("opening:%d", c.Docket.RevisionID)}
	return c.Repo.OpeningOriginal(c.Context, c.Tx, use, frozen.Ref)
}

// openingNameDoc 复用启用模板的证件类别口径，标记域与资料现行值一致。
func openingNameDoc(value string) string {
	return map[string]string{"身份证": "ID", "居民身份证": "ID", "护照": "PASSPORT", "其他": "OTHER"}[value]
}

// work 锁候选并排除本人，同一次装载摘要和可用原件。
func (c OpeningNameCall) work(query CandidateQuery) (openingNameWork, error) {
	rows, err := LockCandidates(c.Context, c.Tx, query)
	if err != nil {
		return openingNameWork{}, err
	}
	// 已识别本人及其根的旧号不进入同名候选，只有其他档案需要人工核对。
	rows = openingOtherCandidates(rows, c.Docket.SubjectKey)
	people, err := openingCandidatePeople(c.Context, c.Tx, c.Docket.TenantID, rows)
	if err != nil {
		return openingNameWork{}, err
	}
	// 有可核原件的候选才声明可用，无照片路径由共用入口另行核实。
	copies, err := loadNameCopyBatch(c.Context, c.Tx, c.Docket, people)
	if err != nil {
		return openingNameWork{}, err
	}
	openingMarkPhotos(rows, copies)
	set, err := c.set(rows)
	if err != nil {
		return openingNameWork{}, err
	}
	return openingNameWork{set: set, people: people, copies: copies}, nil
}

// openingMarkPhotos 只给存在完整可核原件的候选标记可用状态。
func openingMarkPhotos(rows []perstore.Candidate, copies *nameCopyBatch) {
	for i := range rows {
		// 无照片路径由共用入口另行核实，不能在此伪造可用。
		if state := copies.state(rows[i].ID); state != "" {
			rows[i].Photo = state
		}
	}
}

// openingOtherCandidates 排除当前根或已合并到当前根的候选。
func openingOtherCandidates(rows []perstore.Candidate, subject string) []perstore.Candidate {
	out := make([]perstore.Candidate, 0, len(rows))
	for _, row := range rows {
		// 同一根及别名不是同名他人。
		if row.Owner == subject || row.Person == subject {
			continue
		}
		out = append(out, row)
	}
	return out
}

// openingCandidatePeople 按候选原档一次读回人员版本，缺行即拒绝。
func openingCandidatePeople(ctx context.Context, tx *ent.Tx, tenant int64, rows []perstore.Candidate) ([]*ent.HcmPerPerson, error) {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	// 一次读回全部候选人员，再在内存与摘要对应。
	people, err := tx.HcmPerPerson.Query().Where(p.TenantID(tenant), p.IDIn(ids...)).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil || len(people) != len(ids) {
		return nil, roles.ErrConflict
	}
	return people, nil
}

// set 摘要包含候选现行工作、经办链及本组涉及别名。
func (c OpeningNameCall) set(rows []perstore.Candidate) (perstore.CandidateSet, error) {
	if len(rows) > 0 {
		// 候选工作范围按现行在职事实装入，不从页面可见范围裁剪。
		if err := (ProfileWorkQuery{Tenant: c.Docket.TenantID, At: c.At}).nameWorks(c.Context, c.Tx, rows); err != nil {
			return perstore.CandidateSet{}, err
		}
	}
	aliases, err := tenantAliases(c.Context, c.Tx, c.Docket.TenantID)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	handlers, err := openingNameHandlers(c.Context, c.Tx, c.Docket)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	// 组摘要绑定原单、代次、候选和全部经办链。
	set := perstore.CandidateSet{Tenant: c.Docket.TenantID, Book: c.Docket.BookID, Revision: c.Docket.RevisionID, Binding: c.Docket.OwnerBindingID,
		Epoch: c.Docket.MatchEpoch, Basis: c.Docket.BasisDigest, Subject: c.Docket.SubjectKey, Handlers: handlers, Rows: rows}
	set.Aliases = openingAliases(c.Docket.SubjectKey, handlers, rows, aliases)
	return set, nil
}

// openingAliases 只投影本组本人、经办和候选涉及的归并链。
func openingAliases(subject string, handlers []string, rows []perstore.Candidate, aliases map[string]string) map[string]string {
	keys := append([]string{subject}, handlers...)
	for _, row := range rows {
		// 每位候选的原人和现根都要参与归并比对。
		keys = append(keys, row.Person, row.Owner)
	}
	return takeoverAliases(keys, aliases)
}

// openingNameHandlers 取原单现任与历次经办，排除经办本人核对。
func openingNameHandlers(ctx context.Context, tx *ent.Tx, docket *ent.HcmPerDocket) ([]string, error) {
	parties, err := perstore.LoadParties(ctx, tx, docket)
	if err != nil {
		return nil, err
	}
	b, err := tx.HcmPersonBinding.Get(ctx, docket.OwnerBindingID)
	if err != nil || b.PersonKey == "" {
		return nil, roles.ErrConflict
	}
	handlers := append(slices.Clone(parties.Handlers), b.PersonKey)
	slices.Sort(handlers)
	return slices.Compact(handlers), nil
}

// sources 只给现任仍有效的经办派发，无来源时挂起不设默认处理人。
func (c OpeningNameCall) sources(set perstore.CandidateSet) ([]perstore.NameSource, error) {
	owner, err := currentOwner(c.Context, c.Tx, c.Docket)
	if err != nil || !owner.valid || c.Repo.Reviewers == nil {
		return nil, err
	}
	// 共用任务表只接收来源适配器重新核准的合格人。
	rows, err := c.Repo.Reviewers(c.Context, c.Tx, NameDispatch{Docket: c.Docket, Set: set, At: c.At})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// publish 一次写入当前代候选核查行和任务池，任一行失败整笔回滚。
func (c OpeningNameCall) publish(command int64, work openingNameWork, sources []perstore.NameSource) error {
	owner, err := currentOwner(c.Context, c.Tx, c.Docket)
	if err != nil {
		return err
	}
	actor := owner.personKey
	if actor == "" {
		actor = c.Docket.SubjectKey
	}
	state := "BLOCKED"
	if len(sources) > 0 {
		state = "PENDING"
	}
	// 候选逐人写本代核查，摘要和经办身份同一口径。
	p := openingNamePublish{call: c, command: command, digest: work.set.Digest(), actor: actor, state: state, work: work, sources: sources}
	return p.run()
}

// run 按候选人员逐行写入，有可用旧件时复制本任务独立副本。
func (p openingNamePublish) run() error {
	for _, person := range p.work.people {
		// 每个候选独立留核查和任务池。
		if err := p.one(person); err != nil {
			return err
		}
	}
	return nil
}

// one 写一名候选核查，有可用旧件时复制并登记照片状态。
func (p openingNamePublish) one(person *ent.HcmPerPerson) error {
	row, err := p.row(person)
	if err != nil {
		return err
	}
	// 候选可用原件只在本次任务范围内复制。
	if p.work.copies.has(person.ID) {
		if err = p.work.copies.copy(p.call.Context, p.call.Tx, p.call.Repo, p.call.Docket, person, row.ID, p.command); err != nil {
			return err
		}
		if err = p.call.Tx.HcmPerReview.UpdateOne(row).SetPhotoState("AVAILABLE").Exec(p.call.Context); err != nil {
			return err
		}
	}
	return p.pools(row)
}

// row 创建当前代候选核查行，候选业务号取稳定编号。
func (p openingNamePublish) row(person *ent.HcmPerPerson) (*ent.HcmPerReview, error) {
	key := person.PersonNo
	if key == "" {
		key = person.PersonKey
	}
	if key == "" {
		return nil, roles.ErrConflict
	}
	d := p.call.Docket
	return p.call.Tx.HcmPerReview.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).
		SetMemberID(d.OwnerMember).SetBindingID(d.OwnerBindingID).SetActorKey(p.actor).SetCommandID(p.command).
		SetKind("NAME").SetObjectKey(key).SetCandidateID(person.ID).SetMatchEpoch(d.MatchEpoch).SetSetDigest(p.digest).
		SetBasisDigest(d.BasisDigest).SetGeneration(int32(d.MatchEpoch)).SetState(p.state).Save(p.call.Context)
}

// pools 同一候选的每个合格来源各建一条任务池。
func (p openingNamePublish) pools(row *ent.HcmPerReview) error {
	bulk := make([]*ent.HcmPerTaskPoolCreate, 0, len(p.sources))
	for _, src := range p.sources {
		bulk = append(bulk, p.call.Tx.HcmPerTaskPool.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetReviewID(row.ID).
			SetGeneration(row.Generation).SetMemberID(int64(src.Actor.MemberID)).SetBindingID(src.Actor.BindingID).
			SetActorKey(src.Actor.PersonKey).SetSourceKey(src.Source).SetBasisDigest(src.Digest))
	}
	if len(bulk) == 0 {
		return nil
	}
	return p.call.Tx.HcmPerTaskPool.CreateBulk(bulk...).Exec(p.call.Context)
}

// namesFor 以同代候选行构造逐人证明，缺失或非异人结论留待继续核对。
func (c OpeningNameCall) namesFor(work openingNameWork) (perstore.OpeningNames, error) {
	digest := work.set.Digest()
	rows, err := c.nameReviews(digest)
	if err != nil {
		return perstore.OpeningNames{}, err
	}
	// 预期候选按稳定编号与证明一一对应。
	expected, keys := openingExpected(work.set)
	proofs, err := c.proofs(work.set, expected, keys, rows)
	if err != nil {
		return perstore.OpeningNames{}, err
	}
	return perstore.OpeningNames{Epoch: c.Docket.MatchEpoch, Set: digest, Expected: expected, Proofs: proofs}, nil
}

// nameReviews 只读本代同摘要且未失效的候选核对行。
func (c OpeningNameCall) nameReviews(digest string) ([]*ent.HcmPerReview, error) {
	return c.Tx.HcmPerReview.Query().Where(r.TenantID(c.Docket.TenantID), r.BookID(c.Docket.BookID), r.RevisionID(c.Docket.RevisionID),
		r.Kind("NAME"), r.MatchEpoch(c.Docket.MatchEpoch), r.SetDigest(digest), r.StateNEQ("INVALID")).
		Order(ent.Asc(r.FieldCandidateID)).All(c.Context)
}

// openingExpected 按候选行生成稳定证明对象并保留编号到业务号对应。
func openingExpected(set perstore.CandidateSet) ([]perstore.OpeningCandidate, map[int64]string) {
	out := make([]perstore.OpeningCandidate, 0, len(set.Rows))
	keys := map[int64]string{}
	for _, row := range set.Rows {
		// 候选使用原档业务号作为稳定键，避免行位置漂移。
		key := fmt.Sprint(row.ID)
		out = append(out, perstore.OpeningCandidate{Key: key, Root: row.Owner, Version: row.Version, Photo: row.Photo})
		keys[row.ID] = key
	}
	slices.SortFunc(out, func(a, b perstore.OpeningCandidate) int { return stringsCompare(a.Key, b.Key) })
	return out, keys
}

// stringsCompare 按文本比较候选业务号，保证摘要顺序稳定。
func stringsCompare(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// proofs 仅把当前代已通过且异人的结论交给按组判定。
func (c OpeningNameCall) proofs(set perstore.CandidateSet, expected []perstore.OpeningCandidate, keys map[int64]string, rows []*ent.HcmPerReview) ([]perstore.OpeningProof, error) {
	// 逐条核对候选行与预期对象，不把别组结论借入。
	proofs := make([]perstore.OpeningProof, 0, len(rows))
	for _, row := range rows {
		if row.CandidateID == nil || keys[*row.CandidateID] == "" {
			continue
		}
		item := openingExpectedByKey(expected, keys[*row.CandidateID])
		// 结论只绑定当前候选和整组摘要。
		proof, err := c.proof(set, row, item)
		if err != nil {
			return nil, err
		}
		proofs = append(proofs, proof)
	}
	return proofs, nil
}

// openingExpectedByKey 按稳定业务号找回预期候选，不能按行位置猜。
func openingExpectedByKey(expected []perstore.OpeningCandidate, key string) perstore.OpeningCandidate {
	for _, item := range expected {
		if item.Key == key {
			return item
		}
	}
	return perstore.OpeningCandidate{}
}

// proof 组装一条可核结论，核对人须仍绑定有效且非本人组。
func (c OpeningNameCall) proof(set perstore.CandidateSet, row *ent.HcmPerReview, item perstore.OpeningCandidate) (perstore.OpeningProof, error) {
	if item.Key == "" {
		return perstore.OpeningProof{}, roles.ErrConflict
	}
	reviewer, err := openingActorRoot(c.Context, c.Tx, c.Docket.TenantID, row.CheckActorKey)
	if err != nil {
		return perstore.OpeningProof{}, err
	}
	// 被代理人同样还原到根，结论只接受直接办理人。
	principal, err := openingActorRoot(c.Context, c.Tx, c.Docket.TenantID, row.CheckPrincipalKey)
	if err != nil {
		return perstore.OpeningProof{}, err
	}
	// 已核证据和异人结论必须同时成立。
	evidence, verdict := openingProofState(row)
	qualified := openingQualified(c.Context, c.Tx, row, reviewer)
	return perstore.OpeningProof{Candidate: item, Epoch: set.Epoch, Set: set.Digest(), Verdict: verdict, Evidence: evidence,
		Reviewer: reviewer, Principal: principal, Qualified: qualified, Viewed: evidence > 0, Alternate: false}, nil
}

// openingProofState 只把通过且异人的核对行转成启用判定结论。
func openingProofState(row *ent.HcmPerReview) (int64, string) {
	evidence := int64(0)
	if row.ProofID != nil {
		evidence = *row.ProofID
	}
	if row.State == "PASSED" && row.Verdict != nil && *row.Verdict == "DIFFERENT" {
		return evidence, "DISTINCT"
	}
	return evidence, ""
}

// openingActorRoot 将历史别名还原到当前根，空值表示直接办理。
func openingActorRoot(ctx context.Context, tx *ent.Tx, tenant int64, key *string) (string, error) {
	if key == nil || *key == "" {
		return "", nil
	}
	row, err := tx.HcmPerPerson.Query().Where(p.TenantID(tenant), p.PersonKey(*key)).Only(ctx)
	if ent.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return openingPersonRoot(ctx, tx, tenant, row)
}

// openingPersonRoot 未合并记录必须是有效根，已合并记录追到有效根。
func openingPersonRoot(ctx context.Context, tx *ent.Tx, tenant int64, row *ent.HcmPerPerson) (string, error) {
	// 未合并档案必须仍是有效根。
	if row.CanonicalID == nil {
		if row.State != "ACTIVE" {
			return "", roles.ErrConflict
		}
		return row.PersonKey, nil
	}
	root, err := tx.HcmPerPerson.Query().Where(p.TenantID(tenant), p.ID(*row.CanonicalID), p.State("ACTIVE"), p.CanonicalIDIsNil()).Only(ctx)
	if err != nil {
		return "", roles.ErrConflict
	}
	return root.PersonKey, nil
}

// openingQualified 核对人绑定、成员和证明仍有效时才认可原结论。
func openingQualified(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, reviewer string) bool {
	if row.State != "PASSED" || row.CheckActorKey == nil || row.CheckPrincipalKey != nil && *row.CheckPrincipalKey != "" || row.ProofID == nil || reviewer == "" {
		return false
	}
	if row.CheckBindingID == nil || row.CheckMemberID == nil {
		return false
	}
	b, err := tx.HcmPersonBinding.Get(ctx, *row.CheckBindingID)
	// 换绑或结束的原核对人不能再沿用资格。
	if err != nil || b.EndedAt != nil || b.PersonKey != *row.CheckActorKey {
		return false
	}
	m, err := tx.Membership.Get(ctx, uint32(*row.CheckMemberID))
	return err == nil && m.EndAt == nil
}

// openingRoots 列出候选根的稳定去重列表。
func openingRoots(set perstore.CandidateSet) []string {
	out := make([]string, 0, len(set.Rows))
	seen := map[string]bool{}
	for _, row := range set.Rows {
		// 同一根多个原号只回避一次。
		if !seen[row.Owner] {
			seen[row.Owner] = true
			out = append(out, row.Owner)
		}
	}
	slices.Sort(out)
	return out
}

// openingMemberKeys 返回本人根和全部已合并别名，供回避整组核验。
func openingMemberKeys(ctx context.Context, tx *ent.Tx, tenant int64, subject string) ([]string, error) {
	root, err := tx.HcmPerPerson.Query().Where(p.TenantID(tenant), p.PersonKey(subject)).Only(ctx)
	if ent.IsNotFound(err) {
		return []string{subject}, nil
	}
	if err != nil {
		return nil, err
	}
	// 根与指向根的已合并别名一并回避。
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(tenant), p.Or(p.ID(root.ID), p.CanonicalID(root.ID))).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		// 有效根和已合并历史别名均属于本组。
		if row.State == "ACTIVE" || row.State == "MERGED" {
			out = append(out, row.PersonKey)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// NameViewGrant 为启用名单同名原件核看签发限本人、限本代且仍在授权内的凭据。
func (openingNameSource) NameViewGrant(ctx context.Context, tx *ent.Tx, in NameSourceInput, route per.ViewRoute) (per.ViewGrant, error) {
	// 先核企业、单据、修订、查看人和用途，再读取当前授权目标。
	b := openingGrantBuilder{ctx: ctx, tx: tx, in: in, route: route}
	target, err := b.target()
	if err != nil {
		return per.ViewGrant{}, err
	}
	scope, err := openingViewScope(route, target.pool, target.group, [3]int64{target.direct.ID, target.grantID, target.qualification})
	if err != nil {
		return per.ViewGrant{}, err
	}
	return per.ViewGrant{Route: route, Member: int64(target.pool.MemberID), Qualification: target.qualification, Source: target.pool.SourceKey,
		Scope: scope, Allowed: true, Group: target.group, Until: target.direct.ValidUntil}, nil
}

// target 汇总原单、待核行、组摘要、回避、直接授权和企业版本。
func (b openingGrantBuilder) target() (openingGrantTarget, error) {
	if !b.ready() {
		return openingGrantTarget{}, roles.ErrForbidden
	}
	row, poolRow, err := openingViewTarget(b.ctx, b.tx, b.in.Review, b.route)
	if err != nil {
		return openingGrantTarget{}, err
	}
	root, err := openingViewPerson(b.ctx, b.tx, b.route, poolRow)
	if err != nil {
		return openingGrantTarget{}, err
	}
	// 候选全集和回避链按当前密封原单重建。
	group, err := b.group(row, poolRow, root)
	if err != nil {
		return openingGrantTarget{}, err
	}
	return b.finish(row, poolRow, group)
}

// ready 先核调用入参、用途和单据范围，缺项一律拒绝。
func (b openingGrantBuilder) ready() bool {
	if b.ctx == nil || b.tx == nil || b.in.Docket == nil || b.in.Review == nil || b.in.Store.Keys == nil || b.in.At.IsZero() ||
		!b.route.Valid() || b.route.Purpose != "NAME" {
		return false
	}
	return openingViewRoute(b.in.Docket, b.in.Review, b.route)
}

// finish 补齐直接授权和当前企业版本，形成可签发查看凭据。
func (b openingGrantBuilder) finish(row *ent.HcmPerReview, poolRow *ent.HcmPerTaskPool, group string) (openingGrantTarget, error) {
	// 直接授权和当前企业版本决定凭据有效期与资格摘要。
	direct, grantID, err := b.direct(poolRow)
	if err != nil {
		return openingGrantTarget{}, err
	}
	qualification, err := openingViewGuard(b.ctx, b.tx, b.route.Tenant)
	if err != nil {
		return openingGrantTarget{}, err
	}
	return openingGrantTarget{row: row, pool: poolRow, group: group, direct: direct, grantID: grantID, qualification: qualification}, nil
}

// group 重建候选全集并复核摘要、回避链，返回本次组摘要。
func (b openingGrantBuilder) group(row *ent.HcmPerReview, poolRow *ent.HcmPerTaskPool, root string) (string, error) {
	call := OpeningNameCall{Context: b.ctx, Tx: b.tx, Repo: b.in.Store, Docket: b.in.Docket, At: b.in.At}
	query, err := call.query()
	if err != nil {
		return "", roles.ErrForbidden
	}
	work, err := call.work(query)
	if err != nil || row.SetDigest == nil || work.set.Digest() != *row.SetDigest {
		return "", roles.ErrForbidden
	}
	if !b.recused(row, work.set, root) {
		return "", roles.ErrForbidden
	}
	return work.set.Digest(), nil
}

// recused 核对人不能是本人、候选或整条经办链成员。
func (b openingGrantBuilder) recused(row *ent.HcmPerReview, set perstore.CandidateSet, root string) bool {
	if row.CandidateID == nil || root == b.in.Docket.SubjectKey {
		return false
	}
	found := false
	for _, cand := range set.Rows {
		// 候选及其归并别名都参与回避。
		if root == openingCandidateRoot(b.ctx, b.tx, b.route.Tenant, cand.Owner) || root == openingCandidateRoot(b.ctx, b.tx, b.route.Tenant, cand.Person) {
			return false
		}
		if cand.ID == *row.CandidateID {
			found = true
		}
	}
	if !found {
		return false
	}
	return b.handlersClear(set.Handlers, root)
}

// handlersClear 历任经办及其别名根都不得成为本组核对人。
func (b openingGrantBuilder) handlersClear(handlers []string, root string) bool {
	for _, handler := range handlers {
		// 经办根与别名都参与回避。
		if key, err := openingRootKey(b.ctx, b.tx, b.route.Tenant, handler); err == nil && key == root {
			return false
		}
	}
	return true
}

// openingViewRoute 原单、核对行、企业账套、修订、代次和用途必须完全对应。
func openingViewRoute(docket *ent.HcmPerDocket, row *ent.HcmPerReview, route per.ViewRoute) bool {
	return docket.Kind == "REVIEW" && row.Kind == "NAME" && row.MatchEpoch != nil && *row.MatchEpoch == docket.MatchEpoch &&
		route.Tenant == docket.TenantID && route.Book == docket.BookID && route.Case == docket.CaseID && route.Revision == docket.RevisionID &&
		route.OwnerEpoch == docket.OwnerEpoch && route.Review == row.ID && route.Generation == row.Generation
}

// openingViewTarget 锁定仍待核的本代核对行和唯一来源池行。
func openingViewTarget(ctx context.Context, tx *ent.Tx, want *ent.HcmPerReview, route per.ViewRoute) (*ent.HcmPerReview, *ent.HcmPerTaskPool, error) {
	row, err := tx.HcmPerReview.Query().Where(r.ID(want.ID), r.TenantID(route.Tenant), r.BookID(route.Book), r.RevisionID(route.Revision),
		r.Kind("NAME"), r.State("PENDING"), r.Generation(route.Generation)).Only(ctx)
	if err != nil || row.SetDigest == nil {
		return nil, nil, roles.ErrForbidden
	}
	poolRow, err := tx.HcmPerTaskPool.Query().Where(hcmpertaskpool.TenantID(route.Tenant), hcmpertaskpool.BookID(route.Book), hcmpertaskpool.ID(route.Pool),
		hcmpertaskpool.ReviewID(row.ID), hcmpertaskpool.Generation(route.Generation), hcmpertaskpool.TaskIDIsNil(), hcmpertaskpool.ClosedAtIsNil()).Only(ctx)
	if err != nil || poolRow.BindingID != route.Binding || poolRow.SourceKey == "" || !digestOK(poolRow.BasisDigest) {
		return nil, nil, roles.ErrForbidden
	}
	return row, poolRow, nil
}

// openingViewPerson 查看人当前绑定、成员和自然人根必须与任务池一致。
func openingViewPerson(ctx context.Context, tx *ent.Tx, route per.ViewRoute, poolRow *ent.HcmPerTaskPool) (string, error) {
	binding, err := tx.HcmPersonBinding.Get(ctx, route.Binding)
	if err != nil || binding.EndedAt != nil || binding.UserID != route.User || binding.PersonKey == "" {
		return "", roles.ErrForbidden
	}
	member, err := tx.Membership.Get(ctx, uint32(poolRow.MemberID))
	if err != nil || member.EndAt != nil || member.UserID == nil || *member.UserID != uint32(route.User) {
		return "", roles.ErrForbidden
	}
	// 当前绑定人员和任务池人员必须归并到同一有效根。
	root, err := openingRootKey(ctx, tx, route.Tenant, binding.PersonKey)
	if err != nil || root == "" {
		return "", roles.ErrForbidden
	}
	poolRoot, err := openingRootKey(ctx, tx, route.Tenant, poolRow.ActorKey)
	if err != nil || poolRoot != root {
		return "", roles.ErrForbidden
	}
	return root, nil
}

// openingRootKey 按当前归并把历史别名还原到根，缺失即拒绝。
func openingRootKey(ctx context.Context, tx *ent.Tx, tenant int64, key string) (string, error) {
	row, err := tx.HcmPerPerson.Query().Where(p.TenantID(tenant), p.PersonKey(key)).Only(ctx)
	if err != nil {
		return "", err
	}
	if row.CanonicalID == nil {
		// 已归并记录不能作为独立查看人。
		if row.State != "ACTIVE" {
			return "", roles.ErrConflict
		}
		return row.PersonKey, nil
	}
	root, err := tx.HcmPerPerson.Query().Where(p.TenantID(tenant), p.ID(*row.CanonicalID), p.State("ACTIVE"), p.CanonicalIDIsNil()).Only(ctx)
	if err != nil {
		return "", roles.ErrConflict
	}
	return root.PersonKey, nil
}

// openingCandidateRoot 兼容原号或现根键，缺档按原键比较。
func openingCandidateRoot(ctx context.Context, tx *ent.Tx, tenant int64, key string) string {
	root, err := openingRootKey(ctx, tx, tenant, key)
	if err != nil {
		return key
	}
	return root
}

// direct 当前直接授权仍有效且覆盖本店时，返回授权行与授权号。
func (b openingGrantBuilder) direct(poolRow *ent.HcmPerTaskPool) (*ent.HcmDirectGrant, int64, error) {
	directID, grantID, err := openingDirectSource(poolRow.SourceKey)
	if err != nil {
		return nil, 0, err
	}
	direct, err := b.tx.HcmDirectGrant.Get(b.ctx, directID)
	if err != nil || !b.directLive(direct, poolRow) || !b.directWindow(direct) {
		return nil, 0, roles.ErrForbidden
	}
	return direct, grantID, nil
}

// openingDirectSource 只接受合格直授来源键，委托和未知来源不由本适配器签发。
func openingDirectSource(source string) (int64, int64, error) {
	var directID, grantID int64
	if n, err := fmt.Sscanf(source, "direct:%d:grant:%d", &directID, &grantID); err != nil || n != 2 || directID <= 0 || grantID <= 0 {
		return 0, 0, roles.ErrForbidden
	}
	return directID, grantID, nil
}

// directLive 授权行必须属于当前人、本店同名核对且未撤销。
func (b openingGrantBuilder) directLive(direct *ent.HcmDirectGrant, poolRow *ent.HcmPerTaskPool) bool {
	return direct.TenantID == b.route.Tenant && direct.BookID == b.route.Book && direct.BindingID == b.route.Binding &&
		direct.UserID == b.route.User && direct.MembershipID == poolRow.MemberID && direct.ItemID == "per.checkName" &&
		direct.ActionCode == "checkName" && direct.Effect == "ALLOW" && direct.RevokedAt == nil &&
		!b.in.At.Before(direct.ValidFrom) && b.in.At.Before(direct.ValidUntil)
}

// directWindow 按账套业务日核对授权起止日，跨时区不能只看 UTC 日期。
func (b openingGrantBuilder) directWindow(direct *ent.HcmDirectGrant) bool {
	book, err := b.tx.HcmBook.Get(b.ctx, b.route.Book)
	if err != nil {
		return false
	}
	day, err := orgclock.Day(b.in.At, book.TimeZone)
	if err != nil {
		return false
	}
	return day >= direct.DateFrom.Format(time.DateOnly) && day <= direct.DateTo.Format(time.DateOnly)
}

// openingViewGuard 名额授权凭据绑定当前企业并发控制版，撤权后旧摘要失效。
func openingViewGuard(ctx context.Context, tx *ent.Tx, tenant int64) (int64, error) {
	row, err := tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(tenant)).Only(ctx)
	if err != nil || row.Version <= 0 {
		return 0, roles.ErrForbidden
	}
	return row.Version, nil
}

// openingViewScope 本次查看凭据摘要绑定路由、池行、组摘要、授权及企业版本。
func openingViewScope(route per.ViewRoute, poolRow *ent.HcmPerTaskPool, group string, proof [3]int64) (string, error) {
	raw, err := json.Marshal([]any{route, poolRow.ID, poolRow.Version, poolRow.SourceKey, poolRow.BasisDigest, group, proof})
	if err != nil {
		return "", roles.ErrForbidden
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
