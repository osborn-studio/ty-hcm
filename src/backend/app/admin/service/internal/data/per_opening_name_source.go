// 启用名单的同名核对来源：按原名单姓名证件重建候选，交共用任务入口核对。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// OpeningNameSource 由来源原单类别 REVIEW 定位，供同名任务、原件和结论共用。
type OpeningNameSource struct{}

// OpeningNameCall 启用名单同名操作的受控入参，来源只读原单不复写请求。
type OpeningNameCall struct {
	CheckBinding int64                                                 // 仅逐人核准时提供本次核对人的实名绑定
	Periods      func([]perstore.Candidate, []*ent.HcmPerReview) error // 采用时按实际签署人还原经历范围
	Context      context.Context                                       // 请求上下文
	Tx           *ent.Tx                                               // 当前事务
	Repo         SecretRepo                                            // 本企业资料仓储
	Docket       *ent.HcmPerDocket                                     // REVIEW 原单
	At           time.Time                                             // 锁内办理时刻
}

// openingNameWork 一次装载的候选全集、人员行和可复制的候选原件。
type openingNameWork struct {
	peers  []string              // 同一文件已独立核对的其他人，仍须回避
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

// Query 只从原单密封名单读取姓名、证件和受控标记。
func (OpeningNameSource) Query(ctx context.Context, tx *ent.Tx, in NameSourceInput) (CandidateQuery, error) {
	if tx == nil || in.Docket == nil || in.Store.Keys == nil {
		return CandidateQuery{}, roles.ErrConflict
	}
	call := OpeningNameCall{Context: ctx, Tx: tx, Repo: in.Store, Docket: in.Docket, At: in.At}
	return call.query()
}

// Candidates 同一次锁内重建候选全集，供任务明细和结论回读共用。
func (OpeningNameSource) Candidates(ctx context.Context, tx *ent.Tx, in NameSourceInput, q CandidateQuery) (perstore.CandidateSet, error) {
	call := OpeningNameCall{Context: ctx, Tx: tx, Repo: in.Store, Docket: in.Docket, At: in.At}
	if !call.valid() || q.Tenant != in.Docket.TenantID {
		return perstore.CandidateSet{}, roles.ErrConflict
	}
	rows, err := call.otherCandidates(q)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	// 与共用核证入口同一判定，封闭和待读原件不能自行标为缺件。
	if err = MarkNamePhotos(ctx, tx, in.Docket, rows); err != nil {
		return perstore.CandidateSet{}, err
	}
	return call.set(rows)
}

// Originals 只返回本任务候选的独立副本，不借用旧图或别单原件。
func (OpeningNameSource) Originals(ctx context.Context, tx *ent.Tx, in NameSourceInput, v per.ViewRoute) ([]per.Original, error) {
	k, d := in.Command, in.Docket
	if tx == nil || !in.matchesRoute(v) || d.Kind != "REVIEW" || d.MatchEpoch != k.Set.Epoch || d.OwnerEpoch != v.OwnerEpoch || d.BasisDigest != k.Set.Basis {
		return nil, roles.ErrConflict
	}
	// 仅已冻结的缺件候选可走无照片核证，不能在原件读取失败后降级。
	switch candidatePhotoState(k.Set, k.Check.Candidate) {
	case "NEVER", "PURGED":
		return openingMissingOriginals(ctx, tx, in, v)
	case "AVAILABLE":
		// 候选副本必须仍属于当前任务。
	default:
		return nil, roles.ErrConflict
	}
	return k.candidateFiles(ctx, tx, v)
}

// openingMissingOriginals 在当前事务重读密封行和两方原件状态，来源不可读或缺少清除凭据均拒绝。
func openingMissingOriginals(ctx context.Context, tx *ent.Tx, in NameSourceInput, v per.ViewRoute) ([]per.Original, error) {
	query, err := (OpeningNameSource{}).Query(ctx, tx, in)
	if err != nil {
		return nil, err
	}
	packet := NamePacket{Repo: ViewRepo{Store: in.Store}, Route: v, Command: in.Command, Query: query}
	if _, err = packet.rosterDetails(ctx, tx); err != nil {
		return nil, err
	}
	return nil, nil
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
	if err != nil {
		return err
	}
	// 在同一事务内拒绝本人、别名或同名候选经办，包括没有其他候选的情形。
	return call.dispatchGroup(command, work)
}

// dispatchGroup 先按自然人回避，再决定是否需要派发同名核对。
func (call OpeningNameCall) dispatchGroup(command int64, work openingNameWork) error {
	owner, err := currentOwner(call.Context, call.Tx, call.Docket)
	if err != nil {
		return err
	}
	maker := per.ProfileGrant{Actor: owner.personKey}
	excluded := append(openingRoots(work.set), call.Docket.SubjectKey)
	if !owner.valid || !maker.Independent(work.set.Aliases, excluded) {
		return roles.ErrForbidden
	}
	if len(work.people) == 0 {
		return nil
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
	return call.currentState(work, query)
}

// currentState 采用前与详情按同一份当前组逐人比对。
func (call OpeningNameCall) currentState(work openingNameWork, query CandidateQuery) (OpeningNameState, error) {
	set := work.set
	names, err := call.namesFor(work, query)
	if err != nil {
		return OpeningNameState{}, err
	}
	members, err := openingMemberKeys(call.Context, call.Tx, call.Docket.TenantID, call.Docket.SubjectKey)
	if err != nil {
		return OpeningNameState{}, err
	}
	return OpeningNameState{Names: names, Candidates: openingRoots(set), Handlers: set.Handlers, Members: append(members, work.peers...)}, nil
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
	return (OpeningNameSource{}).OpeningQueueQuery(c.Repo, c.Docket, raw)
}

// OpeningQueueQuery 单笔与批量复用同一名单模板、行号和证件种类。
func (OpeningNameSource) OpeningQueueQuery(repo SecretRepo, d *ent.HcmPerDocket, raw []byte) (CandidateQuery, error) {
	rows, err := perfile.OpeningLayout.Check(raw)
	if err != nil || len(rows) == 0 {
		return CandidateQuery{}, roles.ErrConflict
	}
	name, kind, number := openingRowFields(rows[0].Values)
	// 标记域与资料现行值一致，缺姓名或证件不得继续查人。
	marker, err := repo.Keys.DocumentMarker(kind, []byte(number))
	if err != nil || name == "" || marker == "" {
		return CandidateQuery{}, roles.ErrConflict
	}
	return CandidateQuery{Tenant: d.TenantID, Name: name, Document: kind, Marker: marker}, nil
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
	rows, err := c.otherCandidates(query)
	if err != nil {
		return openingNameWork{}, err
	}
	rows, peers, err := c.openingPeers(rows, query)
	if err != nil {
		return openingNameWork{}, err
	}
	return c.openingWorkRows(rows, peers)
}

// openingWorkRows 派发和采用分别批量核验本人及旧档的原件状态。
func (c OpeningNameCall) openingWorkRows(rows []perstore.Candidate, peers []string) (openingNameWork, error) {
	people, err := namePhotoPeople(c.Context, c.Tx, c.Docket, rows)
	if err != nil {
		return openingNameWork{}, err
	}
	// 有可核原件的候选才声明可用，无照片路径由共用入口另行核实。
	copies, err := loadNameCopyBatch(c.Context, c.Tx, c.Docket, people)
	if err != nil {
		return openingNameWork{}, err
	}
	markDispatchPhotos(rows, copies)
	set, err := c.set(rows)
	if err != nil {
		return openingNameWork{}, err
	}
	return openingNameWork{set: set, people: people, copies: copies, peers: peers}, nil
}

// otherCandidates 按当前名单锁定全集，仅排除已确认的本人根及其旧号。
func (c OpeningNameCall) otherCandidates(query CandidateQuery) ([]perstore.Candidate, error) {
	rows, err := LockCandidates(c.Context, c.Tx, query)
	if err != nil {
		return nil, err
	}
	return openingOtherCandidates(rows, c.Docket.SubjectKey), nil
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

// set 名单和入职共用当前在职范围、实际经办链及归并关系的冻结口径。
func (c OpeningNameCall) set(rows []perstore.Candidate) (perstore.CandidateSet, error) {
	aliases, err := tenantAliases(c.Context, c.Tx, c.Docket.TenantID)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	return entryNameSet(c.Context, c.Tx, entrySetInput{Docket: c.Docket, Aliases: aliases, Cands: rows, At: c.At})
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
		if err = p.work.copies.copy(p.call.Context, p.call.Tx, nameCopyRun{repo: p.call.Repo, target: p.call.Docket, person: person, review: row.ID, command: p.command}); err != nil {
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
	b := p.call.Tx.HcmPerReview.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).
		SetMemberID(d.OwnerMember).SetBindingID(d.OwnerBindingID).SetActorKey(p.actor).SetCommandID(p.command).
		SetKind("NAME").SetObjectKey(key).SetCandidateID(person.ID).SetMatchEpoch(d.MatchEpoch).SetSetDigest(p.digest).
		SetBasisDigest(d.BasisDigest).SetGeneration(int32(d.MatchEpoch)).SetState(p.state)
	// 待查状态保持为空，不把无法打开原件计成从未收取。
	if state := p.work.copies.state(person.ID); state != "" {
		b.SetPhotoState(state)
	}
	return b.Save(p.call.Context)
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
func (c OpeningNameCall) namesFor(work openingNameWork, query CandidateQuery) (perstore.OpeningNames, error) {
	set := work.set
	digest := set.Digest()
	rows, err := c.nameReviews(digest)
	if err != nil {
		return perstore.OpeningNames{}, err
	}
	// 预期候选按稳定编号与证明一一对应。
	expected := openingExpected(set)
	if err = c.Periods(set.Rows, rows); err != nil {
		return perstore.OpeningNames{}, err
	}
	live, err := c.liveRosters(work, query)
	if err != nil {
		return perstore.OpeningNames{}, err
	}
	proofs, err := c.proofs(set, expected, rows, live)
	if err != nil {
		return perstore.OpeningNames{}, err
	}
	return perstore.OpeningNames{Epoch: c.Docket.MatchEpoch, Set: digest, Expected: expected, Proofs: proofs}, nil
}

// nameReviews 先取本代冻结行，再与当前摘要比对，防止唯一候选消失后误判为空组。
func (c OpeningNameCall) nameReviews(digest string) ([]*ent.HcmPerReview, error) {
	rows, err := c.Tx.HcmPerReview.Query().Where(r.TenantID(c.Docket.TenantID), r.BookID(c.Docket.BookID), r.RevisionID(c.Docket.RevisionID),
		r.Kind("NAME"), r.MatchEpoch(c.Docket.MatchEpoch)).
		Order(ent.Asc(r.FieldCandidateID)).All(c.Context)
	if err != nil {
		return nil, err
	}
	// 失效和摘要变化都需要重新核对，不得消费原代结论。
	for _, row := range rows {
		if row.State == "INVALID" || row.SetDigest == nil || *row.SetDigest != digest {
			return nil, roles.ErrConflict
		}
	}
	return rows, nil
}

// openingExpected 按候选行生成稳定证明对象并保留编号到业务号对应。
func openingExpected(set perstore.CandidateSet) []perstore.OpeningCandidate {
	out := make([]perstore.OpeningCandidate, 0, len(set.Rows))
	for _, row := range set.Rows {
		// 候选使用原档业务号作为稳定键，避免行位置漂移。
		key := fmt.Sprint(row.ID)
		out = append(out, perstore.OpeningCandidate{Key: key, Root: row.Owner, Version: row.Version, Photo: row.Photo})
	}
	slices.SortFunc(out, func(a, b perstore.OpeningCandidate) int { return stringsCompare(a.Key, b.Key) })
	return out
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

// proofs 一次装载本单凭据和仍可核对全组的人员，按候选原号逐项核实。
func (c OpeningNameCall) proofs(set perstore.CandidateSet, expected []perstore.OpeningCandidate, rows []*ent.HcmPerReview, live openingRosters) ([]perstore.OpeningProof, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	sources, err := c.sources(set)
	if err != nil {
		return nil, err
	}
	seals, err := c.openingSeals(set, live)
	if err != nil {
		return nil, err
	}
	// 只按稳定编号配对，错组、缺件或无效结论交给整组判定拒绝。
	items := map[string]perstore.OpeningCandidate{}
	for _, item := range expected {
		items[item.Key] = item
	}
	return openingConclusions(rows, items, sources, seals), nil
}

// openingSeals 只加载当前修订同代的直接核对凭据，拒绝跨代、代理或借用别的单据。
func (c OpeningNameCall) openingSeals(set perstore.CandidateSet, live openingRosters) (map[int64]*ent.HcmPerEvidence, error) {
	rows, err := c.Tx.HcmPerEvidence.Query().Where(e.TenantID(set.Tenant), e.BookID(set.Book), e.RevisionID(set.Revision),
		e.Edition(set.Epoch), e.PrincipalKeyIsNil(), e.EventKeyHasPrefix("name/")).All(c.Context)
	if err != nil {
		return nil, err
	}
	out := map[int64]*ent.HcmPerEvidence{}
	for _, row := range rows {
		if live.matches(row) {
			out[row.ID] = row
		}
	}
	return out, nil
}

// openingConclusions 按实际核对命令将已核的异人结论交回启用判定。
func openingConclusions(rows []*ent.HcmPerReview, items map[string]perstore.OpeningCandidate, sources []perstore.NameSource, seals map[int64]*ent.HcmPerEvidence) []perstore.OpeningProof {
	var out []perstore.OpeningProof
	for _, row := range rows {
		if row.CandidateID == nil || row.ProofID == nil || row.SetDigest == nil || row.MatchEpoch == nil {
			continue
		}
		item := items[fmt.Sprint(*row.CandidateID)]
		seal := seals[*row.ProofID]
		if !openingSealed(row, item, seal) {
			continue
		}
		// 有件与无件的证明分别使用，不允许互相替代。
		out = append(out, perstore.OpeningProof{Candidate: item, Epoch: *row.MatchEpoch, Set: *row.SetDigest, Verdict: "DISTINCT", Evidence: seal.ID,
			Reviewer: seal.ActorKey, Qualified: openingQualified(row, sources), Viewed: item.Photo == "AVAILABLE", Alternate: item.Photo == "NEVER" || item.Photo == "PURGED"})
	}
	return out
}

// openingSealed 同名入口已在决定事务核对逐件记录，此处复验原命令、身份和候选版次。
func openingSealed(row *ent.HcmPerReview, item perstore.OpeningCandidate, seal *ent.HcmPerEvidence) bool {
	if seal == nil || row.State != "PASSED" || row.Verdict == nil || *row.Verdict != "DIFFERENT" || row.PhotoState == nil || *row.PhotoState != item.Photo {
		return false
	}
	if seal.EventKey != fmt.Sprintf("name/%d/%d", row.ID, seal.CommandID) {
		return false
	}
	// 原档版本和证据摘要同时对应本次核对。
	var saved nameSeal
	return openingSealActor(row, seal) && json.Unmarshal(seal.Basis, &saved) == nil && saved.Review == row.ID &&
		saved.Candidate == *row.CandidateID && saved.Version == item.Version && digestOK(saved.Digest) && saved.Digest == seal.Digest && openingPhotoSeal(item.Photo, saved.Roster)
}

// openingPhotoSeal 只有真实照片核看和有凭据的无图核证两种来源。
func openingPhotoSeal(photo string, roster *nameRosterView) bool {
	if photo == "AVAILABLE" {
		return roster == nil
	}
	if roster == nil || roster.CandidateState != photo || (photo != "NEVER" && photo != "PURGED") {
		return false
	}
	// 缺件状态和原名册、号码、经历三项都须有对应的核对记录。
	p := roster.Proof
	a := p.Archive
	return (roster.State == "NEVER" || roster.State == "PURGED") && p.MissingProof && p.Register && p.Marker && p.History &&
		!p.MarkerMatch && a.Comparison == "DIFFERENT" && a.Revision > 0 && len(a.Identifiers) > 0 && len(a.Jobs) > 0
}

// openingSealActor 实际核对人、成员和实名绑定须与同代凭据一致。
func openingSealActor(row *ent.HcmPerReview, seal *ent.HcmPerEvidence) bool {
	return row.CheckCommandID != nil && seal.CommandID == *row.CheckCommandID &&
		row.CheckActorKey != nil && *row.CheckActorKey == seal.ActorKey && row.CheckMemberID != nil && *row.CheckMemberID == seal.MemberID &&
		row.CheckBindingID != nil && *row.CheckBindingID == seal.BindingID && row.CheckPrincipalKey == nil && int64(row.Generation) == seal.Edition
}

// openingQualified 复用本次重派资格，实名绑定的 HR 无需另有在册员工档案。
func openingQualified(row *ent.HcmPerReview, sources []perstore.NameSource) bool {
	for _, src := range sources {
		// 同一授权必须仍属于原账号绑定和成员。
		if row.SourceKey != nil && src.Source == *row.SourceKey && src.Actor.PersonKey == *row.CheckActorKey &&
			src.Actor.BindingID == *row.CheckBindingID && int64(src.Actor.MemberID) == *row.CheckMemberID {
			return true
		}
	}
	return false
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
