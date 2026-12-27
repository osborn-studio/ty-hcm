// 原单与改期必须在同一企业锁内核清。退件依据不能串换。
package data

import (
	"errors"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// TestPER0032LinkedDate 改期在办时既不能单退原号，也不能单独撤掉原有切片。
func TestPER0032LinkedDate(t *testing.T) {
	c, q := seatPool(t), newSeatOrder(2)
	ctx := t.Context()
	if err := holdSeat(ctx, c, q); err != nil {
		t.Fatal(err)
	}
	// 同根原单的关联办理存在，不能靠“还没有新增席位”断言改期已办结。
	c.HcmPerDocket.Create().SetTenantID(1).SetBookID(1).SetCaseID(3).SetRevisionID(3).
		SetRootCaseID(2).SetParentRevisionID(2).SetKind("ENTRY_DATE").SetSubjectKey(q.Number.Lookup.Root).
		SetCompanyKey("A").SetOrgID(11).SetOwnerMember(1).SetOwnerBindingID(1).SetStage("REVIEW").
		SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(strings.Repeat("a", 64)).SetForm([]byte("{}")).ExecX(ctx)
	checkLinkedReturns(t, c, q)
	// 关联稿件正式作废后原单正常办理。
	c.HcmRevision.UpdateOneID(3).SetApprovalState("VOID").AddVersion(1).ExecX(ctx)
	r := SeatRelease{Reason: "CANCEL", At: q.Number.At, Number: q.Number, Proof: "checked"}
	repeatSeatReturn(t, c, q, r)
}

// checkLinkedReturns 核验两条退回调用都在真正更新前拒绝。
func checkLinkedReturns(t *testing.T, c *ent.Client, q SeatOrder) {
	t.Helper()
	ctx := t.Context()
	err := staffTransaction(ctx, c, func(tx *ent.Tx) error { return ReturnNumber(ctx, tx, *q.Number, "CANCEL") })
	if !errors.Is(err, orgfacts.ErrConflict) {
		t.Error("在办改期单退原号", err)
	}
	// 检查完整预留、版本与首个受理顺位。
	r := SeatRelease{Reason: "CANCEL", At: q.Number.At, Number: q.Number, Proof: "cancel"}
	if err := returnSeats(t, c, q.Document, r); !errors.Is(err, orgfacts.ErrConflict) {
		t.Error("在办改期单退原单", err)
	}
	h := c.HcmPerNumberHold.Query().OnlyX(ctx)
	if h.State != "RESERVED" || h.Version != 1 || c.HcmPerSeat.Query().Where(hcmperseat.State("HELD"), hcmperseat.Version(1)).CountX(ctx) != 2 {
		t.Fatal("改期未结先退号额或席位")
	}
}

// TestPER0032ReleaseProof 原退回重传必须同一凭据。
func TestPER0032ReleaseProof(t *testing.T) {
	c, q := seatPool(t), newSeatOrder(2)
	if err := holdSeat(t.Context(), c, q); err != nil {
		t.Fatal(err)
	}
	r := SeatRelease{Reason: "RETURN", At: q.Number.At, Number: q.Number, Proof: "receipt"}
	repeatSeatReturn(t, c, q, r)
	r.Proof = "another"
	if err := returnSeats(t, c, q.Document, r); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("套用其他回执", err)
	}
}
