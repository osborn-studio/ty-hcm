// 名册只在已取得人员锁的原批事务内读取获权的现行手机，禁止对外直接序列化。
package data

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/tx7do/go-crud/viewer"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	pb "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ExportPhoneRow 只接受导出方冻结的工作、当前资料版和密文引用，不按人猜测最新值。
type ExportPhoneRow struct {
	Person, Work              int64     // 根档案和实际工作编号。
	Company                   string    // 该工作的公司。
	Profile, Edition, Version int64     // 资料主键、资料版号和行版本。
	Ref                       SecretRef // 同企业的 PHONE 密文。
}

// PhoneExportCheck 在同一事务内按原授权交集逐行复核，依据只来自本批和当前办理人。
type PhoneExportCheck struct {
	Actor                    roles.Actor      // 当前办理人，后台使用原申请人。
	Batch, Version, Snapshot int64            // 导出任务、当前处理版本与受理快照。
	Binding                  int64            // 批次原绑定。
	Scope                    string           // 原筛选和选列范围摘要。
	Purpose                  string           // 固定 EXPORT。
	Rows                     []ExportPhoneRow // 独立切片，仅含本企业的手机定位。
}

// PhoneExportAuthorizer 由名册服务一次核对当前会话、导出动作、对象范围、字段及原授权，缺行即拒绝。
// 只读锁内事实，整批无权返回 roles.ErrForbidden，其他故障停止本次读取。
type PhoneExportAuthorizer func(context.Context, *ent.Tx, PhoneExportCheck) (map[ExportPhoneRow]bool, error)

// ExportPhoneValue 仅供事务内组装受控文件，事务结束后清空。
type ExportPhoneValue struct {
	body []byte // 临时正文，不进入序列化。
}

// Bytes 未获权、已失效或版本不匹配返回 nil。不得缓存，使用完即可 clear。
func (v ExportPhoneValue) Bytes() []byte { return v.body }

// Format 各种格式化路径都不得泄露内容。
func (ExportPhoneValue) Format(s fmt.State, _ rune) { _, _ = s.Write([]byte("[受控资料]")) }

// ExportPhones 返回与输入行顺序一致的临时值，调用方负责整批减列或拒办以及提交、回滚。
func (r SecretRepo) ExportPhones(ctx context.Context, tx *ent.Tx, batch *ent.HcmPerBatch, rows []ExportPhoneRow) ([]ExportPhoneValue, error) {
	ctx, err := perlog.Begin(ctx, "EXPORT")
	if err != nil {
		return nil, errSecret
	}
	f := phoneRead{repo: r, tx: tx, rows: rows}
	if err = f.open(ctx, batch); err != nil {
		_ = secretFailure(ctx, err)
		return nil, err
	}
	// 读值、汇总和日志任一失败，清空未交出的临时副本。
	defer f.clear()
	if err = f.read(ctx); err != nil {
		return nil, secretFailure(ctx, err)
	}
	if err = f.audit(ctx); err != nil {
		return nil, secretFailure(ctx, err)
	}
	if perlog.Record(ctx, "OK", nil) != nil || ctx.Err() != nil {
		return nil, errSecret
	}
	return f.deliver()
}

// phoneRead 生命周期限于一笔受控导出，不持有独立数据库连接。
type phoneRead struct {
	repo     SecretRepo         // 企业密钥与实时授权。
	tx       *ent.Tx            // 本次已持锁事务。
	batch    *ent.HcmPerBatch   // 重新读到的实际原批。
	rows     []ExportPhoneRow   // 按冻结顺序的定位。
	out      []ExportPhoneValue // 仅已通过逐行复核的号码有值。
	deadline time.Time          // 批次、租约和已读取资料的最早截止。
}

// accepts 不允许用另外一个事务、账号、账套或用户上下文的锁。
func (f *phoneRead) accepts(ctx context.Context, q *ent.HcmPerBatch) bool {
	a := f.repo.Session
	if f.tx == nil || q == nil || !ownsExport(a, q) || !roles.HoldsPersonnel(f.tx, a, q.ID) || len(f.rows) == 0 || len(f.rows) > perfile.MaxRows {
		return false
	}
	if tx := ent.TxFromContext(ctx); tx != nil && tx != f.tx {
		return false
	}
	// 允许后台的系统上下文，前台则必须对应本次办理人。
	v, ok := viewer.FromContext(ctx)
	return !ok || v.UserID() == 0 || (v.UserID() == uint64(a.UserID) && v.TenantID() == uint64(a.TenantID))
}

// ownsExport 前台及后台的原账号均须与实际批次相符。
func ownsExport(a roles.Actor, q *ent.HcmPerBatch) bool {
	return a.MembershipID > 0 && q.Kind == "EXPORT" && q.TenantID == int64(a.TenantID) && q.BookID == a.BookID && q.OwnerID == int64(a.UserID) &&
		q.BindingID > 0 && q.Version > 0 && digestCode.MatchString(q.ScopeDigest)
}

// open 只复核已存在的原批、原绑定和截止，不重新领取或上锁。
func (f *phoneRead) open(ctx context.Context, q *ent.HcmPerBatch) error {
	if !f.accepts(ctx, q) {
		return roles.ErrForbidden
	}
	now, err := roles.CurrentTime(ctx, f.tx, f.repo.Session.TenantID)
	if err != nil {
		return errSecretFault
	}
	// 固定本次行定位，后续授权回调不能替换待查清单。
	f.rows = slices.Clone(f.rows)
	row, err := f.tx.HcmPerBatch.Query().Where(b.TenantID(q.TenantID), b.BookID(q.BookID), b.ID(q.ID), b.Kind("EXPORT"), b.Version(q.Version),
		b.CommandID(q.CommandID), b.Digest(q.Digest),
		b.ScopeDigest(q.ScopeDigest), b.SnapshotVersion(q.SnapshotVersion), b.OwnerID(q.OwnerID), b.BindingID(q.BindingID), b.ExpiresAtGT(now),
		b.Or(b.StateIn("RECEIVED", "COMPLETED"), b.And(b.State("PROCESSING"), b.LeaseUntilGT(now)))).Only(ctx)
	if err != nil {
		return secretDenied(err)
	}
	return f.bind(ctx, row, now)
}

// bind 只允许本企业原申请人的有效绑定和已装载的手机密钥。
func (f *phoneRead) bind(ctx context.Context, row *ent.HcmPerBatch, now time.Time) error {
	// 旧绑定已结束时，不能借重新登录的账号导出。
	valid, err := f.tx.HcmPersonBinding.Query().Where(pb.ID(row.BindingID), pb.UserID(row.OwnerID), pb.BoundAtLTE(now), pb.EndedAtIsNil(), pb.EvidenceRefNEQ("")).Exist(ctx)
	if err != nil || !valid {
		return roles.ErrForbidden
	}
	f.batch, f.deadline = row, row.ExpiresAt
	f.limit(row.LeaseUntil)
	k := f.repo.Keys
	if k == nil || k.tenant != row.TenantID || k.active["PHONE"] <= 0 {
		return perstore.ErrVaultUnavailable
	}
	return nil
}

// grant 将允许送核的手机定位一次交给导出授权方，缺少授权设施不得改查单件。
func (f *phoneRead) grant(ctx context.Context) (map[ExportPhoneRow]bool, error) {
	b := f.batch
	rows := slices.DeleteFunc(slices.Clone(f.rows), func(row ExportPhoneRow) bool { return !row.valid(b.TenantID) })
	if f.repo.AuthorizeExport == nil || len(rows) == 0 {
		return nil, nil
	}
	q := PhoneExportCheck{Actor: f.repo.Session, Batch: b.ID, Version: b.Version, Snapshot: b.SnapshotVersion,
		Binding: b.BindingID, Scope: b.ScopeDigest, Purpose: "EXPORT", Rows: rows}
	allowed, err := f.repo.AuthorizeExport(ctx, f.tx, q)
	if errors.Is(err, roles.ErrForbidden) {
		return nil, nil
	}
	return allowed, err
}

// valid 依据明示白名单排除卡、证、金额、照片及其他用途。
func (r ExportPhoneRow) valid(tenant int64) bool {
	return r.Ref.Item == "PHONE" && r.Ref.Tenant == tenant && r.Ref.ID > 0 && r.Ref.UID != "" && r.Ref.Version > 0 &&
		r.Person > 0 && r.Work > 0 && r.Company != "" && r.Profile > 0 && r.Version > 0 && r.Edition > 0
}
