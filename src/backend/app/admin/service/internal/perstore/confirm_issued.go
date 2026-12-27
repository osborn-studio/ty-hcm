// 切换后仅按本单已核本人、已采用的工号归属和当前企业正式政策建档。
package perstore

import (
	"context"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// IssuedPerson 仅在执行事务内从已核资料构造，无外部名单键。
type IssuedPerson struct {
	Doc      *ent.HcmPerDocket // 本次批准的原单
	Name     string            `json:"-"` // 密封登记中已核实的姓名
	Document string            // 证件归属域
	Marker   string            `json:"-"` // 企业内核对标记
}

// ConfirmIssued 独立核对同修订实发的号主与原单，未使用名单的登记不造外部标识。
func (q Lookup) ConfirmIssued(ctx context.Context, tx *ent.Tx, v IssuedPerson) (*ent.HcmPerPerson, error) {
	d := v.Doc
	if d == nil || d.PersonID != nil || d.TenantID != q.Tenant || d.BookID != q.Book || v.Name == "" || v.Marker == "" || v.Document == "" {
		return nil, roles.ErrConflict
	}
	s := sourceSnapshot{Lookup: q, scope: approval{Company: d.CompanyKey}, row: evidence{Name: v.Name}, proof: d.BasisDigest}
	key, err := s.personKey(ctx, tx, d.RevisionID)
	if err != nil {
		return nil, err
	}
	if key != d.SubjectKey {
		return nil, roles.ErrConflict
	}
	return s.createIssued(ctx, tx, v)
}

// createIssued 只有既定的入职命令可以递增实际永久号，任何后续失败都回滚。
func (s sourceSnapshot) createIssued(ctx context.Context, tx *ent.Tx, v IssuedPerson) (*ent.HcmPerPerson, error) {
	q, d := s.Lookup, v.Doc
	number, err := q.issuedPersonNumber(ctx, tx)
	if err != nil {
		return nil, err
	}
	p, err := s.insertPerson(ctx, tx, d.RevisionID, personNumbers{d.SubjectKey, number})
	if err != nil {
		return nil, err
	}
	err = tx.HcmPerIdentifier.Create().SetTenantID(q.Tenant).SetOriginBookID(q.Book).SetRevisionID(d.RevisionID).
		SetPersonID(p.ID).SetValidFrom(q.Day).SetProofRef(s.proof).SetKind("VERIFIED").SetNamespace(v.Document).SetSourceKey("verify").SetValueKey(v.Marker).Exec(ctx)
	return p, err
}

// issuedPersonNumber 复用正式编号政策的范围与序列校验，不解析旧版号码配置。
func (q Lookup) issuedPersonNumber(ctx context.Context, tx *ent.Tx) (string, error) {
	key := fmt.Sprintf("person-no-%d", q.Tenant)
	row, err := q.PolicyAt(ctx, tx.Client(), PolicyRead{Kind: "NUMBER", Key: key})
	if err != nil {
		return "", err
	}
	p, err := parsePolicy("NUMBER", row.Spec)
	if err != nil || row.State != "CONFIRMED" || p.Subtype != "PERSON" || !p.numberKey(q.Tenant) {
		return "", roles.ErrConflict
	}
	return NextNumber(ctx, tx, NumberRule{TenantID: q.Tenant, PolicyID: row.ID, Series: p.Series, Prefix: p.Prefix, Width: p.Width})
}

// ArrivalBasis 将正式责任与本次已确认的到岗事实归档为工资回查认可的依据，不改政策原件。
func (p EntryProof) ArrivalBasis(row *ent.HcmPerPolicy) (*ent.HcmPerPolicy, error) {
	b := *row
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	b.Spec, err = normalizedSpec(raw)
	if err != nil {
		return nil, err
	}
	b.Digest = digest(b.Spec)
	return &b, nil
}
