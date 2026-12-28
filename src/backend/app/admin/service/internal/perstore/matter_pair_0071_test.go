// P70 从两本账的原单还原合拆与其他在办事项，复核双向冲突及可见范围。
package perstore

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0071PairDockets 补核统一冲突矩阵未区分的原单动作和发起阶段。
func TestPER0071PairDockets(t *testing.T) {
	for _, item := range []struct {
		kind  string // 原单动作。
		stage string // 原单进度。
		want  string // 还原后的在办阶段。
	}{
		{"IDENTITY", "SUBMIT", "PENDING"},
		{"ENTRY", "FILL", "ISSUED"},
		{"RESCHEDULE_EXIT", "APPROVING", "PENDING"},
		{"CANCEL_EXIT", "APPROVING", "PENDING"},
	} {
		// 每种原单分别与合并及撤销合并交换提交顺序。
		t.Run(item.kind, func(t *testing.T) {
			other := otherMatter70(t, item.kind, item.stage)
			require.Equal(t, item.want, other.Stage)
			checkPair70(t, other, "MERGE", "")
			checkPair70(t, other, "SPLIT", "15")
		})
	}
}

// otherMatter70 另一账套的人员只命中合拆的第二侧，关联变更均保留离职原件。
func otherMatter70(t *testing.T, kind, stage string) per.Matter {
	t.Helper()
	day := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	d := &ent.HcmPerDocket{TenantID: 1, BookID: 2, CaseID: 3, RevisionID: 4, Kind: kind, Stage: stage, SubjectKey: "B", CompanyKey: "co2"}
	r := &ent.HcmRevision{BookID: d.BookID, CaseID: d.CaseID, ID: d.RevisionID, BusinessDate: &day, Payload: []byte("{}")}
	// 改期和取消仍引用核准的原截止，关联例外只能排除自己的前件。
	if kind == "RESCHEDULE_EXIT" || kind == "CANCEL_EXIT" {
		parent := int64(10)
		d.RootCaseID, d.ParentRevisionID = 9, &parent
		r.Payload = []byte(`{"Term":{"axis":"EXIT","company":"co2","effectiveOn":"2026-12-25","last":"2026-12-24"}}`)
	}
	// 和登记校验共用相同的修订解析逻辑。
	m, err := readMatter(d, r)
	require.NoError(t, err)
	return m
}

// checkPair70 仅撤销合并有前件号，两种操作都应查到另一侧在办申请。
func checkPair70(t *testing.T, other per.Matter, kind, prior string) {
	t.Helper()
	sides := &ResolutionProof{FromKey: "A", ToKey: "B", Prior: prior}
	term := &TermProof{Company: "co1", Day: "2026-12-26", Axis: "RESOLUTION", Value: kind, Resolution: sides}
	raw, err := json.Marshal(matterPayload{Term: term})
	require.NoError(t, err)
	// 解析原件后先核实业务种类和另一侧人员，排除错单导致的拒绝。
	d := &ent.HcmPerDocket{TenantID: 1, BookID: 1, CaseID: 5, RevisionID: 6, Kind: "RESOLUTION", Stage: "APPROVING", SubjectKey: "A", CompanyKey: term.Company}
	pair, err := readMatter(d, &ent.HcmRevision{BookID: d.BookID, CaseID: d.CaseID, ID: d.RevisionID, Payload: raw})
	require.NoError(t, err)
	require.Equal(t, kind, pair.Kind)
	require.Equal(t, other.Subject, pair.Other)
	// 两张单都具备合法业务依据，只有在办重叠才拒绝。
	blocked70(t, pair, other)
	blocked70(t, other, pair)
}

// blocked70 无权时不能泄露另一单编号与日期，获权后只定位先单。
func blocked70(t *testing.T, next, first per.Matter) {
	t.Helper()
	hit, err := per.CheckMatters(next, []per.Matter{first})
	require.ErrorIs(t, err, orgfacts.ErrConflict)
	require.Empty(t, hit)
	// 授权只影响披露，不解除互斥。
	first.Visible = true
	hit, err = per.CheckMatters(next, []per.Matter{first})
	require.ErrorIs(t, err, orgfacts.ErrConflict)
	require.Equal(t, first.ID, hit.CaseID)
	require.Equal(t, "2026-12-26", hit.Day)
}
