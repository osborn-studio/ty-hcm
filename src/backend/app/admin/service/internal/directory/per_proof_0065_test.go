// 已签发工资片逐条固定可以复查的来源引用，不把薪资和工号写入来源清单。
package directory

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// original65 构造工作对应的真实段、批准版本及本片依据。
func original65(p PayrollMonth, r PaySlice) *payrollExportSlice {
	s := &ent.HcmPerSegment{ID: p.Posts[0].ID, TenantID: p.Tenant, EmploymentID: p.Job, Version: 3, SegmentNo: r.Segment, Kind: r.Kind,
		RevisionID: 13, OriginBookID: p.Book, ValidFrom: payrollTime(p.Period.From)}
	rev := &ent.HcmRevision{ID: 13, Version: 4, CaseID: 12, RevisionNo: 1, ApprovalState: "APPROVED", TenantID: p.Tenant, BookID: p.Book}
	a := &payrollExportSlice{segment: s, revision: rev, bookID: p.Book, part: orgfacts.Period{From: r.Period.From, Until: r.Period.Until}}
	for _, v := range p.Posts[0].Sources {
		if v.Name != "SCOPE" {
			a.basis = append(a.basis, &ent.HcmPerBasis{ID: v.ID, TenantID: p.Tenant, SegmentID: s.ID, SourceVersion: v.Version,
				RevisionID: v.Revision, Digest: v.Digest, ValidFrom: s.ValidFrom})
		}
	}
	a.basisIDs = payrollExportBasisIDs(a.basis)
	return a
}

// issued65 建立一批已冻结片及其来源，保持主号换版在月内。
func issued65(ctx context.Context, db *ent.Client) payrollSigning {
	p := monthWork()
	splitAxis(&p.Axes, 0, "2028-02-27", "0008")
	return issuedMonth65(ctx, db, p)
}

// issuedMonth65 在同一签发原批准备核算月，既有换号场景与真实工作共用冻片路径。
func issuedMonth65(ctx context.Context, db *ent.Client, p PayrollMonth) payrollSigning {
	b := db.HcmPerBatch.Create().SetID(31).SetTenantID(p.Tenant).SetBookID(p.Book).SetKind("PAYROLL").SetOwnerID(1).SetBindingID(1).
		SetCommandID(31).SetScopeDigest(orgDigest(31)).SetSnapshotVersion(1).SetCriteria([]byte("{}")).SetDigest(orgDigest("工资", 31)).
		SetState("RECEIVED").SetCreatedAt(time.Now()).SetExpiresAt(time.Now().Add(time.Hour)).SaveX(ctx)
	c := payrollSigning{batch: b, snapshot: "snapshot-65", months: []PayrollMonth{p}, sources: map[string]*payrollExportSlice{}}
	// 按冻结时的区间生成原片，供后续独立事务逐行复核。
	rows, _ := p.Preview()
	var builds []*ent.HcmPerSliceCreate
	for i, r := range rows {
		a := original65(p, r)
		c.sources[r.Digest] = a
		ids, _ := json.Marshal(a.basisIDs)
		builds = append(builds, db.HcmPerSlice.Create().SetTenantID(p.Tenant).SetBookID(p.Book).SetBatchID(b.ID).SetOrdinal(int32(i+1)).
			SetSegmentID(a.segment.ID).SetSegmentVersion(a.segment.Version).SetFromDay(payrollTime(a.part.From)).SetUntilDay(payrollTime(a.part.Until)).
			SetPrimaryBookID(p.Book).SetBasisIds(ids).SetSourceRef(payrollExportSource(a.revision)).SetRowDigest(r.Digest).SetSnapshotRef(c.snapshot))
	}
	db.HcmPerSlice.CreateBulk(builds...).ExecX(ctx)
	return c
}

// check65 每次均从原批取后台任务锁再读片，第一次写证，重签只核已采用版本。
func check65(ctx context.Context, db *ent.Client, c payrollSigning, replay bool) error {
	return roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		if _, e := roles.LockPersonnelJob(ctx, tx, c.batch, nil); e != nil {
			return e
		}
		return c.proofs(ctx, tx, replay)
	}).Err
}

// TestPER0065Issued 真实存储后保留全长编号，可重算，旧片和引用不写原值。
func TestPER0065Issued(t *testing.T) {
	ctx, db := data60(t)
	c := issued65(ctx, db)
	if e := check65(ctx, db, c, false); e != nil {
		t.Fatal("签发", e)
	}
	if e := check65(ctx, db, c, true); e != nil {
		t.Fatal("重算", e)
	}
	checkRefs65(t, db.HcmPerSliceProof.Query().AllX(ctx))
	// 仅改变工作轴版本，原签发件必须维持原样。
	c.months[0].Axes[1].Version++
	if e := check65(ctx, db, c, true); !errors.Is(e, roles.ErrConflict) {
		t.Fatal("已采用定版后仍可更换来源", e)
	}
	if db.HcmPerSliceProof.Query().CountX(ctx) != 2 {
		t.Fatal("改写已采用依据")
	}
}

// checkRefs65 核两片主号、长行号、授权依据及无原文。
func checkRefs65(t *testing.T, proof []*ent.HcmPerSliceProof) {
	t.Helper()
	if len(proof) != 2 || proof[0].UseID == proof[1].UseID {
		t.Fatal("工作主号未切版")
	}
	for _, r := range proof {
		if r.PayID != 9007199254740999 || r.RevisionID != 13 || bytes.Contains(r.SourceRows, []byte(`"0007"`)) ||
			bytes.Contains(r.SourceRows, []byte("月薪")) || !bytes.Contains(r.SourceRows, []byte("SCOPE")) {
			t.Fatal("依据缺失或泄露原文")
		}
	}
}

// TestPER0065ProofMismatch 缺片、失配的原依据或原签发记录阻断整批，不留下半份证据。
func TestPER0065ProofMismatch(t *testing.T) {
	ctx, db := data60(t)
	c := issued65(ctx, db)
	if e := check65(ctx, db, c, true); !errors.Is(e, roles.ErrConflict) {
		t.Fatal("凭据缺失当成已采用", e)
	}
	// 只破坏其中一片的批准摘要，验证整批不会部分落库。
	for _, a := range c.sources {
		a.basis[0].Digest = orgDigest("不同批准版本")
		if e := check65(ctx, db, c, false); !errors.Is(e, roles.ErrConflict) {
			t.Fatal("混用依据", e)
		}
		break
	}
	if db.HcmPerSliceProof.Query().CountX(ctx) != 0 {
		t.Fatal("留下部分签发")
	}
}

// TestPER0065ProofSegment 不能把原单连同片一起换成同工作、同号但不同物理行的段。
func TestPER0065ProofSegment(t *testing.T) {
	ctx, db := data60(t)
	c := issued65(ctx, db)
	for _, a := range c.sources {
		a.segment.ID++
		for _, v := range a.basis {
			v.SegmentID = a.segment.ID
		}
	}
	if _, e := c.index(); !errors.Is(e, roles.ErrConflict) {
		t.Fatal("批准行替换了实际任职段", e)
	}
}
