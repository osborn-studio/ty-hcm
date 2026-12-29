// 发起页和工作台共用原册核对案，人员、授权及证明在企业锁内重新取得。
package directory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// OldStaffAccess 资料依赖随实际选账会话注入。
type OldStaffAccess struct {
	SelfAccess
	Materials data.SecretRepo // 企业资料库
}

// 核号错误只说明处置方法，不回显原号或他人身份。
var (
	ErrOldStaffPending = errors.New("原工号待核实，请先由另一位 HR 核对原册或退回补证")
	ErrOldStaffChanged = errors.New("原册依据已变化或已办理，请刷新后重新核实")
	ErrOldStaffTaken   = errors.New("原工号归属或原任职记录有冲突，请退回补证")
	ErrOldStaffRead    = errors.New("请先打开本版原册证明并确认已查看")
	ErrOldStaffDenied  = errors.New("请由有原任职查看权限的另一位 HR 核实原工号，并确认经办授权仍有效")
)

// oldStaffForm 仅保存业务定位和受控引用，登录名、核实说明及证明正文不写入修订。
type oldStaffForm struct {
	RegistrationDigest     string       // 核清时的登记版本和主体依据
	RevisionVersion        int64        // 冻结修订版本
	Registration           string       // 登记键
	Subject                string       // 登记主体
	Name, FormerName       string       // 当前姓名及原册姓名
	Company, Store, Target string       // 公司、原店和本次门店
	From, Until, Start     string       // 原起止与本次到岗日
	Number                 string       // 原样文本
	Intent                 string       // 密钥签发的发单意图
	Maker                  string       // 经办人绑定键
	Command                int64        // 受理命令
	Offer                  int64        `json:",omitempty"` // 仅原经办回查的密封安排
	Note                   int64        // 密封核实说明
	Digest, Extension      string       // 原件摘要及格式
	Size                   int64        // 字节数
	File                   per.Original // 归单后的证明
}

// oldStaffSession 只限当前企业锁内使用。
type oldStaffSession struct {
	OldStaffAccess
	work    *workSession           // 平台命令与事件
	ctx     context.Context        // 事务上下文
	tx      *ent.Tx                // 当前事务
	team    scopeproof.Team        // 有效成员和授权
	me      *scopeproof.Colleague  // 当前实际身份
	aliases map[string]string      // 合并后的实际归属
	fields  perstore.FieldVersions // 公司与门店矩阵
	now     time.Time              // 主库时点
	day     string                 // 本账业务日
}

// oldStaffCase 当前办理版，其他历史版本不得签收。
type oldStaffCase struct {
	*oldStaffSession
	doc  *ent.HcmPerDocket // 独立办理
	form oldStaffForm      // 本版事实
}

// session 同步核对当前账号、绑定、撤权和自然人归根。
func (a OldStaffAccess) session(ctx context.Context, tx *ent.Tx) (*oldStaffSession, error) {
	u := a.User
	now, err := roles.CurrentTime(ctx, tx, u.TenantID)
	if err != nil {
		return nil, err
	}
	k := scopeproof.Key{TenantID: u.TenantID, UserID: u.UserID, MembershipID: u.MembershipID, BookID: u.BookID, Epoch: u.Epoch, Choice: u.Choice, At: now}
	team, err := scopeproof.TeamAt(ctx, tx.Client(), k)
	me := team.Members[u.MembershipID]
	if err != nil || me == nil || me.UserID != u.UserID || me.BindingID <= 0 {
		return nil, ErrOldStaffDenied
	}
	a.Materials.Session = a.personnelActor()
	s := &oldStaffSession{OldStaffAccess: a, ctx: ctx, tx: tx, team: team, me: me, now: now}
	return s, s.loadContext()
}

// loadContext 工作台与单案共用账套营业日和本人回避的归并链。
func (s *oldStaffSession) loadContext() error {
	loc, err := time.LoadLocation(s.team.Book.TimeZone)
	if err != nil {
		return err
	}
	s.day = s.now.In(loc).Format(time.DateOnly)
	s.aliases, err = perstore.PersonnelAliases(s.ctx, s.tx, int64(s.User.TenantID))
	return err
}

// oldStaffWork 只允许在平台选账人员事务内读写。
func oldStaffWork[T any](ctx context.Context, a OldStaffAccess, fn func(*oldStaffSession) (*T, error)) (*T, error) {
	return personnelWork(ctx, a.SelfAccess, personnelWrite, func(w *workSession) (*T, error) {
		s, err := a.session(w.ctx, w.Tx)
		if err != nil {
			return nil, err
		}
		s.work = w
		return fn(s)
	})
}

// loadFields 一次装载整页涉及的公司和门店。
func (s *oldStaffSession) loadFields(companies []string) error {
	v, err := perstore.LoadFieldVersions(s.ctx, s.tx.Client(), int64(s.User.TenantID), companies)
	s.fields = v
	return err
}

// read 旧工作和新门店分别核权，不用发起权限推定可看原任职。
func (s *oldStaffSession) read(m *scopeproof.Colleague) personnelRead {
	q := policy.Request{Tenant: int64(s.User.TenantID), Book: s.User.BookID, At: s.now, Date: s.day, Member: int64(m.MembershipID), Actor: m.Person}
	return personnelRead{q: q, cat: s.team.Catalog, proof: scopeproof.Inspection{Rows: m.Rows}}
}

// history 原号及姓名必须由同一份未撤回的原店查看授权覆盖。
func (x *oldStaffCase) history(m *scopeproof.Colleague) bool {
	v, ok := x.fields.Resolve(x.form.Company, x.doc.OrgID)
	if !ok {
		return false
	}
	read := x.read(m)
	items := personnelItems(read.cat)
	for _, row := range m.Rows {
		if row.Kind != "STORE" || row.Key != x.form.Store || row.Group != "" {
			continue
		}
		// 只接纳能查看该公司离职名单的原店授权。
		p, ok := read.rosterPermit(row, items[row.ItemID], "EXITED")
		if ok && rosterReader(p.Action) && p.limitFields(x.form.Company, v).allowed(read.q) {
			return true
		}
	}
	return false
}

// verify 核对人必须能独立读取原件和姓名。
func (x *oldStaffCase) verify() bool {
	read := x.read(x.me)
	q := read.q
	q.Menu, q.Action, q.State = "personnel", "verify", "VERIFY"
	q.Fields = map[string]string{"name": "read", "materials": "original"}
	items := personnelItems(read.cat)
	// 不得以两份不完整授权拼接原件资格。
	for _, r := range x.me.Rows {
		it := items[r.ItemID]
		if it.Action != "verify" || r.Kind != "STORE" || r.Key != x.form.Target || r.Group != "" {
			continue
		}
		p, err := scopecatalog.NormalizeProfile(it.Profile)
		q.Objects = []string{r.ObjectID}
		if err == nil && approvalAllowed(q, p, r) {
			return true
		}
	}
	return false
}

// allowed 原人失权、换绑、经办代核和员工自核均不受理。
func (x *oldStaffCase) allowed(mine bool) bool {
	m := x.team.Members[uint32(x.doc.OwnerMember)]
	if m == nil || m.BindingID != x.doc.OwnerBindingID || m.Person != x.form.Maker || !x.history(m) || !x.read(m).matchStoreKey(x.form.Target, "entry") {
		return false
	}
	owner, subject := fieldPerson(m.Person, x.aliases), fieldPerson(x.form.Subject, x.aliases)
	if owner == "" || subject == "" || owner == subject {
		return false
	}
	// 经办只能看自己的退补或受理进度。
	if mine {
		return x.me.BindingID == m.BindingID && x.me.MembershipID == m.MembershipID
	}
	checker := fieldPerson(x.me.Person, x.aliases)
	return checker != "" && checker != owner && checker != subject && x.history(x.me) && x.verify()
}

// query 作用域只从当前选账会话取得。
func (s *oldStaffSession) query() *ent.HcmPerDocketQuery {
	return s.tx.HcmPerDocket.Query().Where(d.TenantID(int64(s.User.TenantID)), d.BookID(s.User.BookID), d.Kind("OLD_STAFF"))
}

// decodeOldStaff 回查版本指纹和原店，不接受替换过的办理稿。
func (s *oldStaffSession) decodeOldStaff(doc *ent.HcmPerDocket) (*oldStaffCase, error) {
	x := &oldStaffCase{oldStaffSession: s, doc: doc}
	if json.Unmarshal(doc.Form, &x.form) != nil || doc.CompanyKey != x.form.Company || doc.SubjectKey != x.form.Subject ||
		fmt.Sprint(doc.OrgID) != x.form.Store || doc.BasisDigest != x.digest() {
		return nil, ErrOldStaffChanged
	}
	return x, nil
}

// digest 对规范化结构计算，避免依赖数据库的 JSON 排序。
func (x *oldStaffCase) digest() string {
	return orgDigest("OLD_STAFF", x.doc.CaseID, x.doc.RevisionID, x.doc.OwnerBindingID, x.form)
}

// current 检查本版的期望版本、双方权限及冻结内容。
func (s *oldStaffSession) current(id, version string, mine bool) (*oldStaffCase, error) {
	key, err := per.RecordID(id)
	if err != nil || version == "" {
		return nil, roles.ErrInvalid
	}
	doc, err := s.query().Where(d.RevisionID(key)).ForUpdate().Only(s.ctx)
	if err != nil || fmt.Sprint(doc.Version) != version {
		return nil, ErrOldStaffChanged
	}
	// 锁定当前版本后再核验两人的范围。
	x, err := s.decodeOldStaff(doc)
	if err != nil {
		return nil, err
	}
	if err = s.loadFields([]string{doc.CompanyKey}); err != nil {
		return nil, err
	}
	if !x.allowed(mine) {
		return nil, ErrOldStaffDenied
	}
	return x, x.frozen()
}

// frozen 锁内确认核对案的原修订没有变化。
func (x *oldStaffCase) frozen() error {
	r, err := x.tx.HcmRevision.Get(x.ctx, x.doc.RevisionID)
	if err != nil || r.Version != x.form.RevisionVersion || r.FormKey != "old_staff" || r.CaseID != x.doc.CaseID || r.SubjectKey == nil || *r.SubjectKey != x.form.Subject ||
		r.OwnerBindingID != x.doc.OwnerBindingID || r.OwnerMemberID != int64(x.doc.OwnerMember) || r.ApprovalState != "DRAFT" {
		return ErrOldStaffChanged
	}
	root, err := x.tx.HcmCase.Get(x.ctx, r.CaseID)
	if err != nil || root.CurrentNo != r.RevisionNo || root.ObjectKey != oldStaffKey(x.form.Registration) || root.CompanyKey != x.form.Company {
		return ErrOldStaffChanged
	}
	var f oldStaffForm
	if json.Unmarshal(r.Payload, &f) != nil || f != x.form {
		return ErrOldStaffChanged
	}
	return nil
}

// reply 仅返回本次修订定位。
func (x *oldStaffCase) reply() *api.OldStaffReply {
	stage := x.doc.Stage
	if stage == "COMPLETED" {
		stage = "PASS"
	}
	return &api.OldStaffReply{RevisionId: fmt.Sprint(x.doc.RevisionID), Version: fmt.Sprint(x.doc.Version), State: stage}
}

// ListOldStaff 我的待办按原工号核对过滤，另可查询本人经办的退补案。
func (a OldStaffAccess) ListOldStaff(ctx context.Context, q *api.OldStaffQuery) (*api.OldStaffPage, error) {
	if q.Page == 0 || q.PageSize == 0 || q.PageSize > 100 {
		return nil, roles.ErrInvalid
	}
	return oldStaffWork(ctx, a, func(s *oldStaffSession) (*api.OldStaffPage, error) {
		docs, err := s.queue(q.Mine)
		if err != nil {
			return nil, err
		}
		out, err := s.page(docs, q)
		if err != nil || out.Total == 0 {
			return out, err
		}
		return out, s.oldNames(out)
	})
}

// page 先过滤姓名和权限再计数，无权行不泄露数量。
func (s *oldStaffSession) page(docs []*ent.HcmPerDocket, q *api.OldStaffQuery) (*api.OldStaffPage, error) {
	out := &api.OldStaffPage{}
	for _, doc := range docs {
		x, err := s.decodeOldStaff(doc)
		if err != nil {
			return nil, err
		}
		f := x.form
		if !x.allowed(q.Mine) || !strings.Contains(f.Name, q.Name) && !strings.Contains(f.FormerName, q.Name) {
			continue
		}
		out.Total++
		if out.Total <= int64(q.Page-1)*int64(q.PageSize) || len(out.Items) >= int(q.PageSize) {
			continue
		}
		// 返回可独立核实的经历，不附密文定位和登录信息。
		row := x.reply()
		row.Name, row.FormerName, row.Registration = f.Name, f.FormerName, f.Registration
		row.Number, row.Company, row.Store, row.From, row.Until = f.Number, f.Company, f.Store, f.From, f.Until
		out.Items = append(out.Items, row)
	}
	return out, nil
}

// period 原任职截止按首个失效日处理。
func (f oldStaffForm) period() orgfacts.Period { return orgfacts.Period{From: f.From, Until: f.Until} }

// oldNames 按实际获权行批量加载名称，不查无权人员或原册证明。
func (s *oldStaffSession) oldNames(page *api.OldStaffPage) error {
	day, err := time.Parse(time.DateOnly, s.day)
	if err != nil {
		return err
	}
	q := data.NameBatch{Tenant: s.User.TenantID, Book: s.User.BookID, Day: day}
	for _, row := range page.Items {
		q.Rows = append(q.Rows, data.NameKeys{Company: row.Company, Store: row.Store})
	}
	// 名称缺失沿用统一目录提示，不丢失核对原号。
	names, err := data.LoadPersonnelNames(s.ctx, s.tx.Client(), q)
	if err != nil {
		return err
	}
	for i, v := range names {
		page.Items[i].CompanyName, page.Items[i].StoreName = v.Company, v.Store
	}
	return nil
}
