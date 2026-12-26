// 先提交分块声明，外置密文落盘验读后再标就绪。可按原键安全续传。
package data

import (
	"context"
	"encoding/binary"
	"io"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	part "go-wind-admin/app/admin/service/internal/data/ent/hcmperpart"
	up "go-wind-admin/app/admin/service/internal/data/ent/hcmperupload"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// UploadPart 单块声明和有界字节流，序号从一开始。
type UploadPart struct {
	Plan    UploadPlan // 已核业务意图
	Ordinal int32      // 块序号
	Size    int64      // 申报长度
	Digest  string     // 申报原始字节摘要
	Content io.Reader  `json:"-"` // 仅占位成功后读取
}

// area 外置对象按企业和全局唯一上传命令隔离。
func (p UploadPlan) area() perstore.PartArea {
	return perstore.PartArea{Tenant: p.Tenant, Upload: p.Command}
}

// partSize 所有非末块固定长度，不允许截短、超量或负序号。
func (p UploadPlan) partSize(n int32) int64 {
	if n <= 0 {
		return 0
	}
	left := p.Size - (int64(n)-1)*perstore.ChunkSize
	return max(0, min(left, perstore.ChunkSize))
}

// current 重取已提交的尝试，防止改错、撤权或到期后迟到写。
func (r UploadRepo) current(ctx context.Context, tx *ent.Tx, p UploadPlan) (*ent.HcmPerUpload, error) {
	row, err := tx.HcmPerUpload.Query().Where(up.TenantID(p.Tenant), up.BookID(p.Book), up.CommandID(p.Command),
		up.ID(p.Command), up.State("RECEIVING")).ForUpdate().Only(ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return p.replay(row, r.clock())
}

// Receive 同序同摘要复用已占用键，校验内容后按当前库内进度返回。
func (r UploadRepo) Receive(ctx context.Context, q UploadPart) (int, error) {
	if q.Content == nil || !digestCode.MatchString(q.Digest) || q.Size <= 0 || q.Plan.partSize(q.Ordinal) != q.Size {
		return 0, roles.ErrInvalid
	}
	row, err := r.reserve(ctx, q)
	if err != nil {
		return 0, err
	}
	if err = r.acceptPart(q, row); err != nil {
		return 0, err
	}
	return r.ready(ctx, q, row)
}

// acceptPart 首个字节只在声明持久化后读取。
func (r UploadRepo) acceptPart(q UploadPart, row *ent.HcmPerPart) error {
	plain, err := io.ReadAll(io.LimitReader(q.Content, q.Size+1))
	defer clear(plain)
	if err != nil || int64(len(plain)) != q.Size || sumText(plain) != q.Digest {
		return roles.ErrInvalid
	}
	// 已就绪的分块不再落盘。
	if row.State == "PENDING" && r.storePart(row, plain) != nil {
		return errSecret
	}
	// 进度以实际重读验签为准。
	check, err := r.readPart(row)
	clear(check)
	return err
}

// reserve 同一上传先锁尝试，既有分块只能复用原位置。
func (r UploadRepo) reserve(ctx context.Context, q UploadPart) (*ent.HcmPerPart, error) {
	tx, upload, err := r.locked(ctx, q.Plan)
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(tx.Rollback)
	// 与旧版退钥互斥，登记后缺少可验密文的待存块也会阻止退钥。
	if keyFence(ctx, tx, q.Plan.Tenant, false) != nil {
		return nil, errSecret
	}
	// 已提交占位才允许读取请求体。
	row, err := q.claim(ctx, tx)
	if err != nil {
		return nil, err
	}
	if r.commitBefore(tx, upload.Deadline) != nil {
		return nil, errSecret
	}
	return row, nil
}

// claim 只允许声明完全相同的断点续传。
func (q UploadPart) claim(ctx context.Context, tx *ent.Tx) (*ent.HcmPerPart, error) {
	p := q.Plan
	row, err := partsOf(tx, p).Where(part.Ordinal(q.Ordinal)).Only(ctx)
	if ent.IsNotFound(err) {
		return tx.HcmPerPart.Create().SetUploadID(p.Command).SetTenantID(p.Tenant).SetBookID(p.Book).
			SetOrdinal(q.Ordinal).SetObjectKey(p.area().NewKey()).SetDigest(q.Digest).SetSizeBytes(q.Size).SetState("PENDING").Save(ctx)
	}
	// 不重开封闭或清除中的块。
	if err != nil || row.Digest != q.Digest || row.SizeBytes != q.Size || (row.State != "READY" && row.State != "PENDING") {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// partsOf 批量查询只限本账套、该次尝试。
func partsOf(tx *ent.Tx, p UploadPlan) *ent.HcmPerPartQuery {
	return tx.HcmPerPart.Query().Where(part.TenantID(p.Tenant), part.BookID(p.Book), part.UploadID(p.Command))
}

// partRef 将专用对象键绑定到认证身份，禁止换键挪用。
func partRef(row *ent.HcmPerPart) envelope.SecretRef {
	return envelope.SecretRef{Tenant: row.TenantID, UID: sumText([]byte(row.ObjectKey)), Item: "TEMP"}
}

// storePart 版本号在密文前，验读必须按同版本核实认证标签。
func (r UploadRepo) storePart(row *ent.HcmPerPart, plain []byte) error {
	v, err := r.Store.Keys.seal(partRef(row), plain)
	if err != nil {
		return errSecret
	}
	area := perstore.PartArea{Tenant: row.TenantID, Upload: row.UploadID}
	head := binary.BigEndian.AppendUint32(nil, uint32(v.ref.Version))
	return area.Put(row.ObjectKey, append(head, v.body...))
}

// readPart 完整校验版本、密文、声明长度和摘要，失败不返回原文。
func (r UploadRepo) readPart(row *ent.HcmPerPart) ([]byte, error) {
	area := perstore.PartArea{Tenant: row.TenantID, Upload: row.UploadID}
	data, err := area.Sealed(row.ObjectKey)
	if err != nil || len(data) <= 32 || int64(len(data)) != row.SizeBytes+32 {
		return nil, errSecret
	}
	ref := partRef(row)
	ref.Version = int32(binary.BigEndian.Uint32(data))
	plain, err := r.Store.Keys.open(sealedValue{ref, data[4:]})
	// 内容不符一律隔离。
	if err != nil || sumText(plain) != row.Digest {
		clear(plain)
		return nil, errSecret
	}
	return plain, nil
}

// ready 外部写入完成后复核当前授权和状态，过期只留清理线索。
func (r UploadRepo) ready(ctx context.Context, q UploadPart, row *ent.HcmPerPart) (int, error) {
	tx, upload, err := r.locked(ctx, q.Plan)
	if err != nil {
		return 0, err
	}
	defer cleanup.Finish(tx.Rollback)
	// 并发重复块也必须匹配已占用的原对象。
	live, err := partsOf(tx, q.Plan).Where(part.ID(row.ID), part.Digest(q.Digest), part.ObjectKey(row.ObjectKey), part.SizeBytes(q.Size)).Only(ctx)
	if err != nil || markReady(ctx, tx, live) != nil {
		return 0, roles.ErrConflict
	}
	n, err := partsOf(tx, q.Plan).Where(part.State("READY")).Count(ctx)
	if err != nil || r.commitBefore(tx, upload.Deadline) != nil {
		return 0, errSecret
	}
	return n, nil
}

// markReady 同序重复提交不增版，首次提交恰好更新原始占位。
func markReady(ctx context.Context, tx *ent.Tx, row *ent.HcmPerPart) error {
	if row.State == "READY" {
		return nil
	}
	n, err := tx.HcmPerPart.Update().Where(part.ID(row.ID), part.Version(row.Version), part.State("PENDING")).
		SetState("READY").AddVersion(1).Save(ctx)
	if err != nil || n != 1 {
		return roles.ErrConflict
	}
	return nil
}
