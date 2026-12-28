// 送审前整单取消以在办解除为准，重开或改动原单均不能续期。
package data

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0043CancelledDraftDeadline 12 月 1 日取消的原件从 1 月 1 日起不可用。
func TestPER0043CancelledDraftDeadline(t *testing.T) {
	end := time.Date(2026, 12, 1, 17, 30, 0, 0, time.UTC)
	due := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	doc := &ent.HcmPerDocket{Kind: "ENTRY", Stage: "CANCELLED", CaseID: 1, RevisionID: 2, SubjectKey: "a", CompanyKey: "co", UpdatedAt: due}
	rev := &ent.HcmRevision{ID: 2, ApprovalState: "DRAFT"}
	row := &ent.HcmPerExclusion{CaseID: 1, RevisionID: 2, SubjectKey: "a", CompanyKey: &doc.CompanyKey, ClosedAt: &end}
	f := retentionBatch{revisions: map[int64]*ent.HcmRevision{2: rev}, cancelled: map[int64]*ent.HcmPerExclusion{1: row}}
	check := func(at time.Time, want PurgeDecision) {
		f.at = at
		require.Equal(t, want, f.application(&ent.HcmPerRetention{}, doc, per.RetentionClock{Zone: "UTC"}))
	}
	// 到期前一刻仍可使用，其他修订的解占不能证明本稿已取消。
	check(due.Add(-time.Nanosecond), PurgeKeep)
	check(due, PurgeExpired)
	row.RevisionID++
	check(due, PurgePending)
}
