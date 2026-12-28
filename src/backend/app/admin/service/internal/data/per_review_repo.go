// 入职代录、逐项核验和可写资格由同一原单事务串行处理。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/per"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryReviewCommand 来自上游权限、原件、命令和本人范围复核，拒绝客户端自报身份。
type EntryReviewCommand struct {
	Matrix     per.FieldMatrix     // 当前门店原单业务字段，不含个人授权
	Unchanged  []string            // 配对重封的未变叶子
	Checked    map[string]int64    // 经办核实的只读版本，不生成本人确认
	Tenant     int64               // 用户企业
	Book       int64               // 目的账套
	Member     int64               // 当前经办成员
	Binding    int64               // 当前绑定
	Actor      string              // 已核自然人
	Principal  string              // 委托自然人
	OwnerEpoch int64               // 当前经办代次
	Target     FormTarget          // 当前原单版本
	Command    int64               // 操作命令
	At         time.Time           // 服务器时间
	Digest     string              // 受控摘要
	Action     string              // 转录、改录、提交或核验
	Reason     int64               // 已密封的代录原因
	Permitted  []string            // 在职关系和步骤核准的可写项
	Values     map[string]int64    // 代录字段的新密封引用
	Items      []EntryItemDecision // 核验结论
}

// EntryItemDecision 上游逐项核验和核看后给出的不可变凭据。
type EntryItemDecision struct {
	PhotoState string // 照片核验采用的读数来源
	Expired    *bool  // 人工明确选择的证件有效期结论
	Key        string // 核验字段
	Generation int32  // 本次核验代
	Proof      int64  // 证据引用，按 ProofKind 解释为证据、核看记录或密封核实说明
	Reason     int64  // 受控说明引用
	Pass       bool   // 通过或退回
	ProofKind  string // 空值为逐项证据；VIEW 为 VERIFY 展示记录；PHONE/NOTE 为密封核实说明
	SourceKey  string // 照片项本次原件来源 ASSET/<asset>/<edition>
	Basis      string // 本项当前依据摘要，空时沿用命令摘要
	Asset      int64  // 照片原件编号，VIEW 回查用
	Edition    int64  // 照片原件版本，VIEW 回查用
}

// RecordEntryReview 调用方在命令事务持有权限锁，失败按原事务整体回滚。
func RecordEntryReview(ctx context.Context, tx *ent.Tx, q EntryReviewCommand) error {
	k, err := q.current(ctx, tx)
	if err != nil {
		return err
	}
	form, err := q.draft(ctx, tx, k)
	if err != nil {
		return err
	}
	if err = q.change(ctx, tx, form); err != nil {
		return err
	}
	return q.persist(ctx, tx, k, form.EntryForm)
}

// current 核验、更正和代录传送都以同一原单、填写代次及实际经办身份为准。
func (q EntryReviewCommand) current(ctx context.Context, tx *ent.Tx) (reviewDocket, error) {
	if tx == nil || q.Actor == "" || q.Actor == q.Principal || q.Member <= 0 || q.Binding <= 0 || q.Command <= 0 || q.At.IsZero() || !digestOK(q.Digest) {
		return reviewDocket{}, roles.ErrInvalid
	}
	access, err := tx.HcmPerEntryAccess.Query().Where(e.TenantID(q.Tenant), e.BookID(q.Book), e.CaseID(q.Target.Case),
		e.StateIn("WRITABLE", "PENDING", "READ_ONLY")).ForUpdate().Only(ctx)
	if err != nil {
		return reviewDocket{}, err
	}
	// 转录期间本人仍能读这张单，写入人只在办理稿上切换。
	row, err := currentDocket(ctx, tx, access)
	if err != nil {
		return reviewDocket{}, err
	}
	if !q.matches(row) {
		return reviewDocket{}, roles.ErrConflict
	}
	return reviewDocket{row: row, self: entryWriter(access)}, nil
}

// reviewDocket 保留本人定位，不能以经办人身份取代本人账号。
type reviewDocket struct {
	row  *ent.HcmPerDocket // 已锁当前办理稿
	self string            // 从登记反查的填写人
}

// matches 防止接手、改期或切换填写代次后沿用旧页。
func (q EntryReviewCommand) matches(row *ent.HcmPerDocket) bool {
	return formTarget(row) == q.Target && row.OwnerEpoch == q.OwnerEpoch && row.OwnerMember == q.Member && row.OwnerBindingID == q.Binding
}

// draft 只接收当前未送审修订，不借审批中或已批准的修订继续修改。
func (q *EntryReviewCommand) draft(ctx context.Context, tx *ent.Tx, k reviewDocket) (*materialForm, error) {
	ok, err := tx.HcmRevision.Query().Where(r.ID(q.Target.Revision), r.ApprovalState("DRAFT")).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, roles.ErrConflict
	}
	// 在原单锁内解读已有字段版本，避免覆盖最新值。
	form, err := liveEntryForm(ctx, tx, k, q.At)
	if err != nil {
		return nil, err
	}
	if err = q.restrictProxy(form); err != nil {
		return nil, err
	}
	return &materialForm{EntryForm: form, row: k.row, actor: q.Actor}, nil
}

// change 审核依据和变更字段不能在同一命令混送。
func (q EntryReviewCommand) change(ctx context.Context, tx *ent.Tx, form *materialForm) error {
	if q.Action != "PROXY_SUBMIT" && len(q.Checked) > 0 {
		return roles.ErrInvalid
	}
	switch q.Action {
	case "TO_SELF", "TO_PROXY":
		return q.switchWriter(&form.EntryForm)
	case "PROXY_SAVE", "PROXY_SUBMIT":
		return q.edit(ctx, tx, form)
	case "CHECK":
		return q.check(ctx, tx, form)
	default:
		return roles.ErrInvalid
	}
}

// switchWriter 只在填写或补交时切换，保留本人已保存的所有引用。
func (q EntryReviewCommand) switchWriter(f *EntryForm) error {
	if f.Stage != "FILL" && f.Stage != "SUPPLEMENT" || len(q.Values)+len(q.Items) > 0 {
		return roles.ErrInvalid
	}
	if q.Action == "TO_PROXY" && f.Mode == "SELF" && q.Reason > 0 {
		f.Mode = "PROXY"
		f.Content.Reason, f.Content.ProxyBy, f.Content.ProxyAt = q.Reason, q.Binding, &q.At
	} else if q.Action == "TO_SELF" && f.Mode == "PROXY" && q.Reason == 0 {
		f.Mode = "SELF"
	} else {
		return roles.ErrInvalid
	}
	// 换人后重新计算写入范围及本人确认资格。
	f.Allowed = f.writerFields(q.Matrix)
	f.Content.Truth = 0
	return nil
}

// writerFields 待填按发单矩阵重算，退补只列本单点名可改的项。经办自身权限只在写入时求交。
func (f EntryForm) writerFields(matrix per.FieldMatrix) []string {
	fields := slices.Clone(f.Allowed)
	if f.Stage == "SUPPLEMENT" {
		fields = nil
		for key, item := range f.Content.Returns {
			if entryField(key) && !item.ReadOnly && (item.Reason > 0 || item.recollects(key)) {
				fields = append(fields, key)
			}
		}
		slices.Sort(fields)
	} else if matrix != nil {
		fields = matrix.EntryWritable()
	}
	// 共用现值在任一填写方式下均只读。
	if f.shared {
		fields = slices.DeleteFunc(fields, sharedField)
	}
	return fields
}

// persist 原单与核验凭据一起提交，切步骤或填写方式必须另升代。
func (q EntryReviewCommand) persist(ctx context.Context, tx *ent.Tx, k reviewDocket, f EntryForm) error {
	payload, err := entryFormBytes(f)
	if err != nil {
		return err
	}
	// 表格和可写范围必须与结论同事务落盘。
	u := q.docketUpdate(tx, k, f, payload)
	// 姓名及证件改动同时使旧查重依据过期。
	if err = q.persistNames(ctx, tx, k, u); err != nil {
		return err
	}
	// 切步骤或填写方式另升填写代并收回旧页面写资格。
	if k.row.Stage != f.Stage || k.row.FillMode != f.Mode {
		k.writer(u, f)
	}
	return u.Exec(ctx)
}

// formPayload 已编码的表单和可写集合，避免更新语句参数过多。
type formPayload struct {
	raw     []byte // 本版受控表单
	allowed []byte // 本步可写字段
}

// entryFormBytes 先校验表单与可写集合，失败整笔不落库。
func entryFormBytes(f EntryForm) (formPayload, error) {
	raw, err := json.Marshal(f.Content)
	if err != nil {
		return formPayload{}, err
	}
	allowed, err := entryWritable(f.Allowed)
	if err != nil {
		return formPayload{}, err
	}
	return formPayload{raw: raw, allowed: allowed}, nil
}

// docketUpdate 汇总本版形式和代次更新；核验只追加结论不改业务依据。
func (q EntryReviewCommand) docketUpdate(tx *ent.Tx, k reviewDocket, f EntryForm, payload formPayload) *ent.HcmPerDocketUpdateOne {
	u := tx.HcmPerDocket.UpdateOne(k.row).Where(d.Version(q.Target.Version), d.FillEpoch(q.Target.Epoch), d.OwnerEpoch(q.OwnerEpoch)).
		SetStage(f.Stage).SetFillMode(f.Mode).SetForm(payload.raw).SetAllowedFields(payload.allowed).AddVersion(1).SetUpdatedAt(q.At)
	// 逐项核验只追加结论，不改表单业务依据，已核照片依据仍与当前表单一致。
	if q.Action != "CHECK" {
		u.SetBasisDigest(q.Digest)
	}
	return u
}

// persistNames 资料变化时作废旧候选并使当前查重代上升。
func (q EntryReviewCommand) persistNames(ctx context.Context, tx *ent.Tx, k reviewDocket, u *ent.HcmPerDocketUpdateOne) error {
	if !entryMatchChanged(q.Values) {
		return nil
	}
	if err := invalidateDocketNames(ctx, tx, k.row, q.At); err != nil {
		return err
	}
	u.AddMatchEpoch(1)
	return nil
}

// writer 切换时只允许当前经办绑定或本单登记的本人账号。
func (k reviewDocket) writer(u *ent.HcmPerDocketUpdateOne, f EntryForm) {
	u.AddFillEpoch(1)
	if f.Stage != "FILL" && f.Stage != "SUPPLEMENT" {
		u.ClearWriterRef()
		return
	}
	if f.Mode == "PROXY" {
		u.SetWriterRef(fmt.Sprintf("binding:%d", k.row.OwnerBindingID))
		return
	}
	u.SetWriterRef(k.self)
}
