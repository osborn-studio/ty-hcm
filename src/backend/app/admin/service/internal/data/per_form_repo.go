// 本人受限会话在原单锁内复核身份、当前修订、填写人和可写项。
package data

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	root "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// FormTarget 防止同一页面跨原单、旧修订或填写人写入。
type FormTarget struct {
	Case     int64 // 原单
	Revision int64 // 当前修订
	Version  int64 // 办理版本
	Epoch    int64 // 填写代次
}

// FormValue 仅保存字段密文或材料集合的不可变版引用。
type FormValue struct {
	Ref       int64  `json:"ref,string"`                 // 受控引用
	Edition   int64  `json:"edition,string"`             // 字段版次
	Unchanged int64  `json:"unchanged,string,omitempty"` // 整卡或证件配对重封时未变项沿用最后实际修改版
	Source    string `json:"source"`                     // 本人、代录或只读现值
}

// ChangedEdition 对应实际改变的叶子，配对项仅换密文不构成更正。
func (v FormValue) ChangedEdition() int64 {
	if v.Unchanged > 0 {
		return v.Unchanged
	}
	return v.Edition
}

// FormReturn 补交项以退回时的版本为基准，确认只读项不得改值。
type FormReturn struct {
	Recollect bool    `json:"recollect,omitempty"` // 末份工作截止后系统点名重采
	Reason    int64   `json:"reason,string"`       // 逐项原因引用
	More      []int64 `json:"more,omitempty"`      // 同一补交项的其余独立原因引用
	Edition   int64   `json:"edition,string"`      // 待更新或重新核对的版本
	ReadOnly  bool    `json:"readOnly,omitempty"`  // 只需重认
}

// FormContent 落库值只保存受控引用及核验依赖。
type FormContent struct {
	ReviewOrigin map[string]int64              `json:"reviewOrigin,omitempty"` // 退撤换稿沿用的逐项原核验命令
	Renewal      *per.ProxyRenewal             `json:"renewal,omitempty"`      // 共用资料重核前件
	Retake       bool                          `json:"retake,omitempty"`       // 最后一份工作截止后已重置本单基线。
	Revision     int64                         `json:"revision,omitempty"`     // 原件所属的业务修订
	Originals    per.OriginalSet               `json:"originals,omitzero"`     // 身份证明独立于银行卡
	Card         per.Original                  `json:"card,omitzero"`          // 独立的整卡原件
	Pictures     map[string]per.Original       `json:"pictures,omitempty"`     // 当前归单的逐槽照片
	Version      json.RawMessage               `json:"version,omitempty"`      // 归单版本快照，不参与业务判断
	Registration json.RawMessage               `json:"registration,omitempty"` // 登记表引用快照，具体核验以字段为准
	Cards        []per.Original                `json:"cards,omitempty"`        // 本版全部卡照原件
	Phone        *Comparison                   `json:"phone,omitempty"`        // 手机号电话核实用途与代次
	ReviewFloor  map[string]int32              `json:"reviewFloor,omitempty"`  // 关联变更后核验代下限，与原件版号分离
	Comparisons  map[per.PhotoField]Comparison `json:"comparisons,omitempty"`  // 与 0022 共用的逐项核验依据
	EntryRefs                                  // 核准安排和代录记录
	Fields       map[string]FormValue          `json:"fields,omitempty"`       // 各字段当前版本
	Returns      map[string]FormReturn         `json:"returns,omitempty"`      // 已点名补交
	Truth        int64                         `json:"truth,string,omitempty"` // 本版真实性证据
}

// EntryForm 限同一事务内使用，外部输出另作字段投影。
type EntryForm struct {
	profileAt time.Time   // 仅供本人当前工作和档案校验使用的锁内业务时刻
	shared    bool        // 锁内已查到有效工作时，共用值禁止直接改动
	Target    FormTarget  // 当前版本
	Stage     string      // 当前步骤
	Mode      string      // 当前填写方式
	Allowed   []string    // 当前允许改动的字段
	Content   FormContent // 受控引用
	Writable  bool        // 当前本人能否填写
}

// SelfWrite 由核实服务在同一事务内提交，引用由资料密封服务生成。
type SelfWrite struct {
	Session identity.EntryScope // EntrySession 结果
	Target  FormTarget          // 页面持有的版本
	At      time.Time           // 办理时间
	Digest  string              // 本次命令受控摘要
	Values  map[string]int64    // 实际变更字段及密封后的引用
	Confirm map[string]int64    // 逐项重认的只读版本
	Submit  bool                // 本次是否提交
	Truth   int64               // 提交时新建的真实性证据
	Command int64               // 本次提交命令
	Store   SecretRepo          // 提交查重的受控读取
}

// formTarget 版本和填写代都从当前办理稿取得。
func formTarget(row *ent.HcmPerDocket) FormTarget {
	return FormTarget{Case: row.CaseID, Revision: row.RevisionID, Version: row.Version, Epoch: row.FillEpoch}
}

// LoadEntryForm 与提交共用入口核验，取消单只经状态入口查看。
func LoadEntryForm(ctx context.Context, tx *ent.Tx, s identity.EntryScope, at time.Time) (EntryForm, error) {
	if tx == nil || at.IsZero() || s.Binding <= 0 || s.User == 0 || s.Member == 0 || s.Epoch <= 0 {
		return EntryForm{}, roles.ErrForbidden
	}
	access, err := tx.HcmPerEntryAccess.Query().Where(e.ID(s.Access), e.Version(s.Version), e.BindingID(s.Binding), e.Epoch(s.Epoch),
		e.TenantID(int64(s.Tenant)), e.BookID(s.Book), e.CaseID(s.Case), e.UserID(int64(s.User)), e.MemberID(int64(s.Member)),
		e.StateIn("WRITABLE", "READ_ONLY"), e.Or(e.ExpiresAtIsNil(), e.ExpiresAtGT(at))).ForUpdate().Only(ctx)
	if err != nil {
		return EntryForm{}, entryMoved(err)
	}
	// 原单当前修订优先，旧办理稿不得遮盖新版本。
	row, err := currentDocket(ctx, tx, access)
	if err != nil {
		return EntryForm{}, err
	}
	return (reviewDocket{row: row, self: entryWriter(access)}).selfEntryForm(ctx, tx, access, at)
}

// selfEntryForm 会话期限仍按认证时钟校验，已建档人员的在职范围和共用值按企业锁内时刻判断。
func (k reviewDocket) selfEntryForm(ctx context.Context, tx *ent.Tx, access *ent.HcmPerEntryAccess, at time.Time) (EntryForm, error) {
	row := k.row
	if row.PersonID != nil {
		var err error
		at, err = roles.CurrentTime(ctx, tx, uint32(row.TenantID))
		if err != nil {
			return EntryForm{}, err
		}
	}
	// 与后续计划、当前资料版和用途核对保持同一时刻。
	form, err := liveEntryForm(ctx, tx, k, at)
	form.Writable = access.State == "WRITABLE" && row.FillMode == "SELF" && row.WriterRef != nil && *row.WriterRef == entryWriter(access) &&
		(row.Stage == "FILL" || row.Stage == "SUPPLEMENT")
	return form, err
}

// currentDocket 持原单锁复查当前修订，按公司、员工及业务限定办理稿。
func currentDocket(ctx context.Context, tx *ent.Tx, a *ent.HcmPerEntryAccess) (*ent.HcmPerDocket, error) {
	c, err := tx.HcmCase.Query().Where(root.ID(a.CaseID), root.TenantID(a.TenantID), root.BookID(a.BookID), root.BusinessCode("PER")).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	revision, err := tx.HcmRevision.Query().Where(r.CaseID(c.ID), r.TenantID(c.TenantID), r.BookID(c.BookID), r.RevisionNo(c.CurrentNo), r.FormKey("entry")).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	// 入职修订以核准门店定位，本人只从该原单的已核登记取得。
	g, err := tx.HcmPerRegistration.Query().Where(reg.ID(a.RegistrationID), reg.TenantID(a.TenantID), reg.IssueBookID(a.BookID),
		reg.CaseID(c.ID), reg.CompanyKey(c.CompanyKey), reg.State("VERIFIED"), reg.VerifiedRefNotNil(), reg.AliasIDIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	return registeredDocket(ctx, tx, revision, g)
}

// registeredDocket 新稿核准门店、旧稿核对原登记人，始终要求办理人指向同一登记。
func registeredDocket(ctx context.Context, tx *ent.Tx, revision *ent.HcmRevision, g *ent.HcmPerRegistration) (*ent.HcmPerDocket, error) {
	row, err := tx.HcmPerDocket.Query().Where(d.TenantID(g.TenantID), d.BookID(g.IssueBookID), d.CaseID(revision.CaseID), d.RevisionID(revision.ID),
		d.Kind("ENTRY"), d.CompanyKey(*g.CompanyKey), d.SubjectKey(g.SubjectKey)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	issue := EntryIssue{Store: uint32(row.OrgID), Registration: EntryRegistration{Subject: g.SubjectKey}}
	if row.OrgID <= 0 || row.OrgID != int64(issue.Store) || !issue.subjectMatches(revision) {
		return nil, roles.ErrConflict
	}
	// 审批中和已批准稿即使仍残留填写标志，也不开放修改。
	if revision.ApprovalState != "DRAFT" && (row.Stage == "FILL" || row.Stage == "SUPPLEMENT") {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// decodeForm 拒绝不认识的持久字段，避免保存时静默丢弃其他证据。
func decodeForm(row *ent.HcmPerDocket) (EntryForm, error) {
	f := EntryForm{Target: formTarget(row), Stage: row.Stage, Mode: row.FillMode}
	dec := json.NewDecoder(bytes.NewReader(row.Form))
	dec.DisallowUnknownFields()
	if dec.Decode(&f.Content) != nil || f.Content.Offer <= 0 || json.Unmarshal(row.AllowedFields, &f.Allowed) != nil {
		return EntryForm{}, roles.ErrInvalid
		// 已经归单的证件与银行卡均随本修订办理。
	}
	if f.Content.Revision != 0 && f.Content.Revision != row.RevisionID {
		return EntryForm{}, roles.ErrConflict
	}
	if _, err := entryWritable(f.Allowed); err != nil {
		return EntryForm{}, err
	}
	if f.Content.Fields == nil {
		f.Content.Fields = map[string]FormValue{}
	}
	return f, nil
}

// CanEdit 退补只能修改点名项，单靠允许列表不能改只读项。
func (f EntryForm) CanEdit(key string) bool {
	if !entryField(key) || !slices.Contains(f.Allowed, key) {
		return false
	}
	item, ok := f.Content.Returns[key]
	if f.Stage == "SUPPLEMENT" {
		return ok && (item.Reason > 0 || f.Content.requiresRecollection(key)) && !item.ReadOnly
	}
	return f.Stage == "FILL" && (!ok || !item.ReadOnly)
}
