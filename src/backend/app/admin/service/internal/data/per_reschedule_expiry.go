// 改期证件有效期重核按原批准修订追加证据，绑定新日期、照片版本、核验人与查看凭据。
package data

import (
	"context"
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// DateExpiryEvent 改期证件有效期重核在证据表中的事件键。
const DateExpiryEvent = "RESCHEDULE_EXPIRY"

// DateExpiryBasis 重核结论的受控依据，照片依据摘要已经绑定日期与原批准修订。
type DateExpiryBasis struct {
	Revision   int64  `json:"revision"`   // 原单已批修订
	Day        string `json:"day"`        // 重核针对的拟生效日
	Conclusion string `json:"conclusion"` // CURRENT 或 EXPIRED
	ReasonRef  int64  `json:"reasonRef"`  // 密封说明引用，未填为空
	PhotoBasis string `json:"photoBasis"` // 当前证件照片版本依据
	Asset      int64  `json:"asset"`      // 证件原件号
	Edition    int64  `json:"edition"`    // 证件原件版本
	ViewProof  int64  `json:"viewProof"`  // 本次查看凭据记录
	Member     int64  `json:"member"`     // 核验成员
	Binding    int64  `json:"binding"`    // 核验绑定
	Epoch      int64  `json:"epoch"`      // 核验账号代次
	Actor      string `json:"actor"`      // 核验自然人
	OwnerEpoch int64  `json:"ownerEpoch"` // 原单经办代次
}

// DateExpiryRecord 一条已追加的有效期重核结论。
type DateExpiryRecord struct {
	ID     int64           // 证据记录号
	At     time.Time       // 重核时刻
	Digest string          // 依据摘要
	Basis  DateExpiryBasis // 受控依据
}

// DateExpiryAppend 追加有效期证据所需的已锁原单、命令、依据和时刻。
type DateExpiryAppend struct {
	Doc     *ent.HcmPerDocket // 已锁原入职办理稿
	Command int64             // 本次重核命令
	Basis   DateExpiryBasis   // 受控结论依据
	At      time.Time         // 事务时刻
}

// AppendDateExpiry 追加一条结论，不修改原修订的任何核验行。
func AppendDateExpiry(ctx context.Context, tx *ent.Tx, in DateExpiryAppend) (*DateExpiryRecord, error) {
	if tx == nil || in.Doc == nil || in.Command <= 0 || in.At.IsZero() || !validDateExpiryBasis(in.Basis) {
		return nil, flow.ErrInvalid
	}
	// 先按原修订和事件键取得下一版，避免覆盖已有结论。
	edition, err := nextDateExpiryEdition(ctx, tx, in.Doc, in.Basis.Revision)
	if err != nil {
		return nil, err
	}
	// 结论摘要只从受控依据计算，行内不保存原文。
	row, err := createDateExpiryEvidence(ctx, tx, in, edition)
	if err != nil {
		return nil, err
	}
	// 过期通过必须把密封说明引用挂在同一证据行。
	if err = attachDateExpiryReason(ctx, tx, row, in.Basis.ReasonRef); err != nil {
		return nil, err
	}
	return &DateExpiryRecord{ID: row.ID, At: row.CreatedAt, Digest: row.Digest, Basis: in.Basis}, nil
}

// createDateExpiryEvidence 按版本条件写入结论行，摘要只从受控依据计算。
func createDateExpiryEvidence(ctx context.Context, tx *ent.Tx, in DateExpiryAppend, edition int64) (*ent.HcmPerEvidence, error) {
	raw, err := json.Marshal(in.Basis)
	if err != nil {
		return nil, err
	}
	b := in.Basis
	row, err := tx.HcmPerEvidence.Create().SetTenantID(in.Doc.TenantID).SetBookID(in.Doc.BookID).SetRevisionID(b.Revision).
		SetEventKey(DateExpiryEvent).SetEdition(edition).SetBasis(raw).SetDigest(sumText(raw)).
		SetActorKey(b.Actor).SetMemberID(b.Member).SetBindingID(b.Binding).SetCommandID(in.Command).
		SetCreatedAt(in.At).Save(ctx)
	if err != nil {
		return nil, err
	}
	return row, nil
}

// attachDateExpiryReason 说明引用只写到本次新行，旧结论保持不变。
func attachDateExpiryReason(ctx context.Context, tx *ent.Tx, row *ent.HcmPerEvidence, reasonRef int64) error {
	if reasonRef <= 0 {
		return nil
	}
	if _, err := tx.HcmPerEvidence.UpdateOne(row).SetReasonRef(reasonRef).Save(ctx); err != nil {
		return err
	}
	row.ReasonRef = &reasonRef
	return nil
}

// validDateExpiryBasis 只接受完整结论、当前照片和真实核验身份。
func validDateExpiryBasis(b DateExpiryBasis) bool {
	if b.Revision <= 0 || b.Day == "" || b.Asset <= 0 || b.Edition <= 0 || b.PhotoBasis == "" || b.ViewProof <= 0 ||
		b.Member <= 0 || b.Binding <= 0 || b.Epoch <= 0 || b.Actor == "" || b.OwnerEpoch <= 0 {
		return false
	}
	if b.Conclusion != "CURRENT" && b.Conclusion != "EXPIRED" {
		return false
	}
	// 已过期仍通过必须留有密封的核实原因。
	return b.Conclusion != "EXPIRED" || b.ReasonRef > 0
}

// nextDateExpiryEdition 按原批准修订和事件键追加版本，锁内唯一递增。
func nextDateExpiryEdition(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, revision int64) (int64, error) {
	last, err := tx.HcmPerEvidence.Query().Where(hcmperevidence.TenantID(doc.TenantID), hcmperevidence.BookID(doc.BookID),
		hcmperevidence.RevisionID(revision), hcmperevidence.EventKey(DateExpiryEvent)).Order(ent.Desc(hcmperevidence.FieldEdition)).First(ctx)
	if ent.IsNotFound(err) {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	return last.Edition + 1, nil
}

// DateExpiryLookup 按原单、已批修订和新日期查找服务端已有结论。
type DateExpiryLookup struct {
	Doc      *ent.HcmPerDocket // 已锁原入职办理稿
	Revision int64             // 原单已批修订
	Day      string            // 拟生效日
}

// FindDateExpiry 只返回与新日期和当前照片版本完全一致的最近一次有效结论。
func FindDateExpiry(ctx context.Context, tx *ent.Tx, q DateExpiryLookup) (*DateExpiryRecord, error) {
	if tx == nil || q.Doc == nil || q.Revision <= 0 || q.Day == "" {
		return nil, flow.ErrInvalid
	}
	photo, err := CurrentPhoto(q.Doc, per.IDExpiry, q.Day, "MANUAL")
	if err != nil {
		return nil, nil
	}
	rows, err := listDateExpiryEvidence(ctx, tx, q.Doc, q.Revision)
	if err != nil {
		return nil, err
	}
	return pickDateExpiry(rows, q.Revision, q.Day, photo), nil
}

// listDateExpiryEvidence 按版本倒序一次取出该修订已有的全部重核结论。
func listDateExpiryEvidence(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, revision int64) ([]*ent.HcmPerEvidence, error) {
	return tx.HcmPerEvidence.Query().Where(hcmperevidence.TenantID(doc.TenantID), hcmperevidence.BookID(doc.BookID),
		hcmperevidence.RevisionID(revision), hcmperevidence.EventKey(DateExpiryEvent)).
		Order(ent.Desc(hcmperevidence.FieldEdition), ent.Desc(hcmperevidence.FieldID)).All(ctx)
}

// pickDateExpiry 逐条比对日期、原件版本和依据摘要，遇到首条匹配即返回。
func pickDateExpiry(rows []*ent.HcmPerEvidence, revision int64, day string, photo per.PhotoRequest) *DateExpiryRecord {
	for _, row := range rows {
		var b DateExpiryBasis
		if json.Unmarshal(row.Basis, &b) != nil {
			continue
		}
		// 换照片、换版本或换日期后旧结论立即不再匹配。
		if matchDateExpiry(b, revision, day, photo) {
			return &DateExpiryRecord{ID: row.ID, At: row.CreatedAt, Digest: row.Digest, Basis: b}
		}
	}
	return nil
}

// matchDateExpiry 结论必须针对同一修订、日期、原件和版本依据。
func matchDateExpiry(b DateExpiryBasis, revision int64, day string, photo per.PhotoRequest) bool {
	if b.Revision != revision || b.Day != day || b.Asset != photo.Asset || b.Edition != photo.Edition || b.PhotoBasis != photo.Basis {
		return false
	}
	if b.Conclusion != "CURRENT" && b.Conclusion != "EXPIRED" {
		return false
	}
	return b.Conclusion != "EXPIRED" || b.ReasonRef > 0
}
