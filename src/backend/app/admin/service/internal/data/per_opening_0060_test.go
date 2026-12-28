// 企业锁内核全部公司原号，归属检查只读，不能登记新号主或推进流水。
package data

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// inspectOpening 代表全组通过资格、原号及在办判定后的仓储回查。
func inspectOpening(t *testing.T, c *ent.Client, numbers map[string]string) ([]string, error) {
	t.Helper()
	var review []string
	err := staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		var e error
		review, e = CheckOpeningNumbers(t.Context(), tx, OpeningNumbers{Tenant: 1, Person: "worker", Original: numbers})
		return e
	})
	return review, err
}

// TestPER0060Original 同号跨公司或已合并别名允许，历史号主为异人则整组拒绝。
func TestPER0060Original(t *testing.T) {
	c := staffDatabase(t)
	seedStaffIdentity(t, c, 13, "J")
	claim := archiveClaim()
	claim.Company, claim.Subject = "Y", "other"
	if err := tryOwner(t.Context(), c, claim); err != nil {
		t.Fatal(err)
	}
	// 乙原号前导零不能忽略。
	if _, err := inspectOpening(t, c, map[string]string{"J": "0007", "Y": "7"}); err != nil {
		t.Fatal(err)
	}
	if got, err := inspectOpening(t, c, map[string]string{"J": "0007", "Y": "0007"}); !errors.Is(err, orgfacts.ErrConflict) || len(got) != 0 {
		t.Fatal("覆盖原主", err)
	}
	if n, err := c.HcmPerStaffOwner.Query().Count(t.Context()); n != 1 || err != nil {
		t.Fatal("回查擅自认领原号", err)
	}
}

// TestPER0060Identifier 只有标识没有号主的历史号码也要拦截。
func TestPER0060Identifier(t *testing.T) {
	c := staffDatabase(t)
	seedStaffIdentity(t, c, 12, "J")
	if _, err := inspectOpening(t, c, map[string]string{"Y": "0007", "J": "0007"}); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("异人同号获准", err)
	}
	if _, err := inspectOpening(t, c, map[string]string{"Y": "0007", "J": "7"}); err != nil {
		t.Fatal("跨公司误拦", err)
	}
}

// TestPER0060Max 补录旧号抬高最大流水只给出重核公司，不新发号也不改现有预留。
func TestPER0060Max(t *testing.T) {
	c := prepareNumbers(t, 42)
	got, err := inspectOpening(t, c, map[string]string{"J": "J00060", "Y": "Y00042"})
	if err != nil || len(got) != 1 || got[0] != "J" {
		t.Fatal("遗漏核上限", got, err)
	}
	if n, err := c.HcmPerNumberHold.Query().Count(t.Context()); err != nil || n != 0 {
		t.Fatal("启用名单挤占新号", err)
	}
	if v, err := inspectOpening(t, c, map[string]string{"J": "J00042"}); err != nil || len(v) > 0 {
		t.Fatal("未抬高最大流水", err)
	}
}

// selectedOpening 模拟 0058 的已选组和送核回执，只传已验权限、原件和来源的资料。
func selectedOpening(number string) perstore.OpeningGroup {
	a := per.ActionArea{Book: 1, Company: "J", Store: "A"}
	h := per.ActionAuthority{Root: "hr1", Action: "enroll_submit", Basis: "grant1", Tenant: 1, Areas: []per.ActionArea{a}}
	k := per.ActionAuthority{Root: "hr2", Action: "enroll_check", Basis: "grant2", Tenant: 1, Areas: []per.ActionArea{a}}
	b := perstore.OpeningBasis{Group: 8, Attempt: "review", Digest: "lines", Facts: "facts", Maker: h.Basis, Checker: k.Basis, Count: 1}
	q := perstore.OpeningReview{Person: "worker", Members: []string{"worker"}, Tenant: 1, Maker: h, Checker: k}
	// 已核准免占，避免引入其他部门的编制。
	r := perstore.OpeningRow{Origin: "line", Area: a, Number: number, Person: q.Person, Pay: "pay", HiredOn: "2021-01-01", Enabled: "2026-01-01",
		Profile: perstore.OpeningProfile{Name: "n", Phone: "p", Card: "c", Document: "d"},
		Job:     per.SeatNeed{Job: "job", Quota: "quota", FTE: "1", Labor: true, Exempt: true, Reason: "approved"}}
	return perstore.OpeningGroup{Frozen: b, Current: b, Review: q, Names: perstore.OpeningNames{Epoch: 1, Set: "set"},
		Rows: []perstore.OpeningRow{r}, Complete: true, Day: "2026-01-01"}
}

// TestPER0060Locked 原号改变最大值先交配置核定，异人冲突退组，不对名单执行直接写入。
func TestPER0060Locked(t *testing.T) {
	c := prepareNumbers(t, 42)
	claim := archiveClaim()
	claim.Subject = "other"
	if err := tryOwner(t.Context(), c, claim); err != nil {
		t.Fatal(err)
	}
	checkOpeningModes(t, c)
}

// checkOpeningModes 每次独立进入同一企业锁。
func checkOpeningModes(t *testing.T, c *ent.Client) {
	t.Helper()
	for number, want := range map[string]string{"0007": "RETURN", "J00060": "RECHECK", "J00002": "APPLY"} {
		err := staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
			g := selectedOpening(number)
			d, e := InspectOpening(t.Context(), tx, 1, func() (OpeningAttempt, error) {
				return OpeningAttempt{Group: g, Status: "ACCEPTED", Verdict: "PASS"}, nil
			})
			// 不得向失败组交付部分写入。
			if d.Action != want || d.Group != 8 || (len(d.Plan.Create) > 0) != (want == "APPLY") {
				t.Error("原号与整组采用脱节", number, d.Action, e)
			}
			return e
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestPER0060OpeningBookDay 同一瞬间按原任职账套日期判主岗与待遇，不按连接或服务器日期。
func TestPER0060OpeningBookDay(t *testing.T) {
	ctx, c := entryDB(t)
	for i, zone := range []string{"Asia/Shanghai", "UTC"} {
		c.HcmBook.Create().SetTenantID(1).SetCode(zone).SetName(zone).SetTimeZone(zone).SetStatus("ENABLED").SetID(int64(i + 7)).ExecX(ctx)
	}
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	day := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	q := OpeningFactQuery{Tenant: 1, At: day.Add(-time.Hour)}
	scope, err := q.activeDays(ctx, tx, []ProfileUse{{Book: 7, Work: 1}, {Book: 8, Work: 2}})
	require.NoError(t, err)
	// 上海已进入新的一天，UTC 仍适用旧段。
	for book, want := range map[int64]bool{7: true, 8: false} {
		got, err := scope.current(book, day, nil)
		require.NoError(t, err)
		require.Equal(t, want, got)
		old, err := scope.current(book, day.AddDate(0, 0, -1), &day)
		require.NoError(t, err)
		require.Equal(t, !want, old)
	}
}

// TestPER0060OpeningSeal 无图旧档采纳异人结论时还要逐项核对留证内容。
func TestPER0060OpeningSeal(t *testing.T) {
	ctx, tx, p := rosterPacket28(t)
	_, err := p.OpenDetail(ctx, tx)
	require.NoError(t, err)
	decideRoster28(t, ctx, tx, p)
	row := tx.HcmPerReview.GetX(ctx, p.Command.Review)
	proof := tx.HcmPerEvidence.GetX(ctx, *row.ProofID)
	item := perstore.OpeningCandidate{Photo: "NEVER", Version: p.Command.Check.Version}
	require.True(t, openingSealed(row, item, proof))
	// 即便凭据编号相同，缺少比对结果或名册依据也不能启用。
	var seal nameSeal
	require.NoError(t, json.Unmarshal(proof.Basis, &seal))
	seal.Roster.Proof.Archive.Comparison = "UNKNOWN"
	proof.Basis, err = json.Marshal(seal)
	require.NoError(t, err)
	require.False(t, openingSealed(row, item, proof))
	seal.Roster = nil
	proof.Basis, err = json.Marshal(seal)
	require.NoError(t, err)
	require.False(t, openingSealed(row, item, proof))
}
