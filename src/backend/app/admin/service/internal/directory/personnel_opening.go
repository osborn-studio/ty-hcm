// 名单的核对与入职发单分开，所有步骤都在当前经办及企业锁内重新取证。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	post "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
	"strconv"
	"time"
)

// openingSession 事务内核准的岗位、待遇及完整人组。
type openingSession struct {
	*importSession
	retained bool                   // 本次锁内核实的本人有效证件归属
	original []byte                 // 按人切分或统一过末位字母的原件，和上传内容相同时为空
	parts    []*openingSession      // 按原件顺序核准的公司主岗
	origin   string                 // 本行在企业内的工号来源
	in       *api.OpeningRequest    // 仅在本次请求存在
	vault    data.SecretRepo        // 当前企业受控存储
	lookup   perstore.Lookup        // 当日获权范围
	rule     perstore.OpeningPolicy // 雇主启用及永久号
	duty     *perstore.DutyFacts    // 工资组合和责任资料
	post     *ent.HcmPerPostVersion // 核准岗位
	row      perfile.Row            // 原始物理行
	unit     perstore.ImportGroup   // 已核验组
	frozen   openingFrozen          // 受理时依据
	line     *ent.HcmPerImportLine  // 已解封并重核的原行
	group    *ent.HcmPerGroup       // 原组
	rev      *ent.HcmRevision       // 独立修订
	command  *ent.HcmCommand        // 当前命令
}

// openingFrozen 保留原件引用和经办身份，不写入敏感原文。
type openingFrozen struct {
	NameGroup     int            `json:",omitempty"` // 原文件内同名人员组的首行，用于获权后再计数
	Stores        []int64        `json:",omitempty"` // 按原行排列的跨店授权范围
	TemplateStore string         `json:",omitempty"` // 选择模板与永久号规则的原门店
	Batch         string         `json:",omitempty"` // 合并展示所用文件凭据
	Duplicate     bool           `json:",omitempty"` // 文件内同名不同证件
	Template      string         // 模板业务键
	Facts         string         // 已核准依赖
	Subject       string         // 归根标识
	Actor         string         // 原经办人
	Member        uint32         // 原成员
	User          uint32         // 原账号
	Epoch         int64          // 原账号代次
	Binding       int64          // 实名绑定
	Maker         string         // 原来源
	Attempt       string         // 原尝试
	Ref           data.SecretRef // 加密原件
	Person        int64          // 已核在册人员，零表示首次建档
}

// Opening 核对者仅能按原组办理，不能替换文件和适用政策。
func (s SelfAccess) Opening(ctx context.Context, in *api.OpeningRequest, vault data.SecretRepo, step string) (out *api.OpeningReply, err error) {
	action := "enroll_submit"
	if step == "review" {
		action = "enroll_check"
	}
	if !matchKey(in.RequestId) || vault.Keys == nil {
		return nil, roles.ErrInvalid
	}
	// 实际资格随每次业务请求在人员锁内重新确定。
	err = s.fileAction(ctx, in.ObjectId, fileAccess{action, true}, func(job *importSession) error {
		x := &openingSession{importSession: job, in: in, vault: vault}
		x.lookup = perstore.Lookup{Tenant: int64(job.Actor.TenantID), Book: job.Actor.BookID, Store: job.store, Day: job.validToday(), Key: in.TemplateKey}
		var e error
		out, e = x.processOpening(step)
		return e
	})
	return out, err
}

// processOpening 预检返回问题与依赖凭据，提交重算后才能创建待核修订。
func (x *openingSession) processOpening(step string) (*api.OpeningReply, error) {
	if step != "submit" && x.in.FirstRow != 0 {
		return nil, roles.ErrInvalid
	}
	if step == "review" {
		return x.reviewOpening()
	}
	if x.in.GroupId != "" || x.in.Decision != "" || x.in.ReturnReason != "" {
		return nil, roles.ErrInvalid
	}
	return x.receiveOpening(step)
}

// receiveOpening 受理前重放先查原号，避免已生效资料使本次重放误判重名。
func (x *openingSession) receiveOpening(step string) (*api.OpeningReply, error) {
	// 重新生成的原件只在本次请求内使用。
	defer func() { clear(x.original) }()
	x.frozen = openingFrozen{Template: x.in.TemplateKey, Actor: x.access.q.Actor, Member: x.Actor.MembershipID, User: x.Actor.UserID, Epoch: x.Actor.Epoch, Binding: x.binding, Attempt: x.openingAttempt()}
	if step == "submit" {
		x.frozen.Facts = x.in.Snapshot
		if old, err := x.openingPrior("PER_SUBMIT"); err != nil || old != nil {
			return old, err
		}
	}
	// 预检只交付行级报告，正式提交重核原件。
	if step == "preview" {
		return x.reportOpening()
	}
	return x.sendOpening(step)
}

// sendOpening 人组受理继续沿用原命令、占号和同名派发。
func (x *openingSession) sendOpening(step string) (*api.OpeningReply, error) {
	if step != "submit" {
		return nil, roles.ErrInvalid
	}
	// 多人预检按指定首行重算，单人沿用原提交。
	if x.in.FirstRow > 0 {
		if err := x.selectOpening(); err != nil {
			return nil, err
		}
	} else if err := x.directOpening(); err != nil {
		return nil, err
	}
	return x.submitOpening()
}

// directOpening 没有指定首行的单人提交不经过选人，同样先核对新交的证件号码。
func (x *openingSession) directOpening() error {
	_, rows, err := x.newSheet()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(rows, func(r perfile.Row) bool { return len(r.Issues) > 0 }) {
		return roles.ErrInvalid
	}
	return x.prepareSingle()
}

// prepareSingle 沿用原单人快照，重复提交不得替换原件。
func (x *openingSession) prepareSingle() error {
	if err := x.prepareOpening(x.content()); err != nil {
		return err
	}
	if x.in.Snapshot != x.frozen.Facts {
		return roles.ErrConflict
	}
	return nil
}

// replyOpening 仅交付原组标识与当前办理状态。
func (x *openingSession) replyOpening(state string) *api.OpeningReply {
	out := &api.OpeningReply{State: state, Snapshot: x.frozen.Facts, BatchKey: x.frozen.Batch}
	if x.group != nil {
		out.GroupId = fmt.Sprint(x.group.ID)
	}
	return out
}

// prepareOpening 每次使用相同的模板与逐行校验，跨人组不能截取第一行办理。
// 独立核对也从这里重读已受理的原件，所以不在这里核对证件号码，新交的名单由 newSheet 核对。
func (x *openingSession) prepareOpening(raw []byte) error {
	q := x.lookup
	t, err := perstore.LoadImportTemplate(x.ctx, x.Tx.Client(), q, perfile.OpeningLayout)
	if err != nil {
		return err
	}
	rows, err := perfile.OpeningLayout.Check(raw)
	if err != nil || len(rows) == 0 || rows[0].Values["公司"] != t.Company {
		return roles.ErrInvalid
	}
	// 先校验全部行的门店动作，再加载原号及在册人员。
	if err = x.checkStores(rows); err != nil {
		return err
	}
	if err = x.bindRows(rows); err != nil {
		return err
	}
	return x.freezeOpening(t)
}

// bindRows 新名单按一位员工整组办理，各公司的岗位、薪资和原号独立保留。
func (x *openingSession) bindRows(rows []perfile.Row) error {
	x.row = rows[0]
	if err := x.openingIdentity(rows); err != nil {
		return err
	}
	facts := map[int]perfile.ImportIdentity{}
	for i, r := range rows {
		v := r.Values
		if len(r.Issues) > 0 || !x.sameProfile(v) {
			return roles.ErrInvalid
		}
		a := perfile.ImportIdentity{Company: v["公司"], Subject: x.frozen.Subject, StaffNo: v["原工号"], Book: x.lookup.Book}
		facts[r.Line] = a
		// 首行承载本账套主单，后续公司保留各自核准版本。
		if err := x.addPart(i, r, a.Origin(x.lookup.Tenant)); err != nil {
			return err
		}
	}
	return x.bindOpening(rows, facts)
}

// sameProfile 共用值须逐项同意，不以同名代替同证件。
func (x *openingSession) sameProfile(v map[string]string) bool {
	for _, k := range []string{"姓名", "手机号", "证件类型", "证件号码", "开户银行", "银行卡号"} {
		if x.row.Values[k] != v[k] {
			return false
		}
	}
	return true
}

// addPart 本行先按当期独立雇主版本核实。
func (x *openingSession) addPart(i int, r perfile.Row, key string) error {
	y := x
	if i > 0 {
		y = &openingSession{importSession: x.importSession, in: x.in, vault: x.vault, lookup: x.lookup, frozen: x.frozen, row: r}
	}
	y.origin = key
	if err := y.openingFacts(); err != nil {
		return err
	}
	x.parts = append(x.parts, y)
	return nil
}

// openingFacts 启用日决定岗位和工资组合的择期，不从真实入职日回溯占用。
func (x *openingSession) openingFacts() error {
	q, v := x.lookup, x.row.Values
	rule, err := q.OpeningPolicy(x.ctx, x.Tx.Client(), perstore.OpeningSite{Company: v["公司"], Store: v["门店"], Existing: x.frozen.Person > 0})
	if err != nil {
		return err
	}
	x.rule, q.Day, q.Store = rule, rule.Day, v["门店"]
	x.duty, err = q.Duty(x.ctx, x.Tx.Client(), perstore.DutyRequest{Company: v["公司"], Group: v["工资组"]})
	if err != nil {
		return err
	}
	// 用稳定岗位与真实组织核对，不按名称猜测。
	org, err := strconv.ParseInt(q.Store, 10, 64)
	if err != nil {
		return roles.ErrInvalid
	}
	x.post, err = x.Tx.HcmPerPostVersion.Query().Where(post.TenantID(q.Tenant), post.BookID(q.Book), post.EmployerKey(v["公司"]), post.OrgID(org),
		post.PositionKey(v["岗位"]), post.ReplacedByIsNil(), post.ValidFromLTE(q.Day), post.Or(post.ValidUntilIsNil(), post.ValidUntilGT(q.Day))).Only(x.ctx)
	if err != nil {
		return err
	}
	return x.checkOpeningRow()
}

// checkOpeningRow 启用只带入仍在进行的试用，历史试用日期照实保留。
func (x *openingSession) checkOpeningRow() error {
	v, t := x.row.Values, x.row.IssueTerms()
	day := x.rule.Day.Format(time.DateOnly)
	if fmt.Sprint(x.post.DepartmentID) != v["部门"] || t.Arrangement.Start > day || !per.IsKnownRelation(t.Arrangement.Relation) || !t.ValidCapacity() || !t.ValidTrial() {
		return roles.ErrConflict
	}
	// 对照启用首日的实际状态，不能套用新发入职单的默认值。
	status := "正式"
	if t.Arrangement.TrialUntil >= day {
		status = "试用期"
	}
	if v["员工状态"] != status {
		return roles.ErrConflict
	}
	_, err := per.EntryAmount(t.Arrangement.PayAmount)
	return err
}

// openingIdentity 已核在册人员按同证或原号复用，其他同名仍须先核实。
func (x *openingSession) openingIdentity(rows []perfile.Row) error {
	v := x.row.Values
	marker, err := x.vault.Keys.DocumentMarker(per.DocumentKind(v["证件类型"]), []byte(v["证件号码"]))
	if err != nil {
		return err
	}
	oid, oroot, err := x.ownerPerson(rows)
	if err != nil {
		return err
	}
	// 同证件与原号必须指向同一现档，否则按冲突或新档处理。
	return x.matchOpeningIdentity(openingMatch{marker: marker, oid: oid, oroot: oroot})
}

// bindOpening 对照全组原工号与真实人员键生成稳定组号。
func (x *openingSession) bindOpening(rows []perfile.Row, facts map[int]perfile.ImportIdentity) error {
	q := x.lookup
	g, err := perfile.OpeningLayout.Bind(q.Tenant, rows, facts)
	if err != nil || len(g) != 1 || g[0].Issue != "" {
		return roles.ErrConflict
	}
	x.unit = perstore.ImportGroup{Tenant: q.Tenant, Book: q.Book, Key: g[0].Key, Digest: g[0].Digest}
	for _, y := range x.parts {
		x.unit.Lines = append(x.unit.Lines, perstore.ImportRoute{Row: y.row.Line, Book: q.Book, Origin: y.origin})
	}
	return nil
}

// linkParts 账套内同一人组共用一份核对修订及同一命令。
func (x *openingSession) linkParts() {
	for _, y := range x.parts {
		y.rev, y.group, y.command, y.frozen, y.unit = x.rev, x.group, x.command, x.frozen, x.unit
	}
}
