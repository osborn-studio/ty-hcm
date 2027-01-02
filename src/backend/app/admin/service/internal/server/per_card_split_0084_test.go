// 合并后换过工资卡再拆开，主档留新卡，拆出去的恢复合并前的卡，没有可恢复的按待补处理。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	seg "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
)

// 三张合成卡号，只用于判断各工作显示的是哪一张。
const (
	oldCard84    = "000012345678"     // 合并前各自的卡
	newCard84    = "0000123412341234" // 第一次换的卡
	latestCard84 = "0000567856785678" // 第二次换的卡
)

// pairCards84 一对已合并档案，合并结果和双方原档留作拆开后的对照。
type pairCards84 struct {
	*mergedCard84Case
	a, b   *ent.HcmPerPerson // 被并档案、主档
	merged object            // 已生效的合并
}

// cardless84 合并前先按期清除指定一侧的工资卡。
type cardless84 struct {
	from, to bool // 被并方、主档
}

// clear 清除走正式仓储，返回仍可核对的证件方向。
func (c cardless84) clear(t *testing.T, x *formal0037, a, b *ent.HcmPerPerson) {
	t.Helper()
	if c.from {
		expirePair29(t, x, *activePair29(x, a.ID, "CARD").SecretID)
	}
	if c.to {
		expirePair29(t, x, *activePair29(x, b.ID, "CARD").SecretID)
	}
}

// catalog84 同时配置合拆、换卡、改手机和详情查阅，各项权限仍须分别授予。
func catalog84(rows []object) []object {
	return detailCatalog5(cardCatalog27(phoneCatalog26(pairCatalog29(rows))))
}

// mergePair84 两人分别入职后双人核准合并，再授予换卡和详情查阅。
func mergePair84(t *testing.T, c cardless84) *pairCards84 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: catalog84})
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	c.clear(t, x, a, b)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成同人核对", "requestId": rand.Text()}
	merged := pairApply29(t, x, q)
	require.Equal(t, "APPLIED", merged["execution"])
	// 经办提交、另一人核对，详情由经办查阅。
	for _, action := range []string{"card_edit", "phone_edit", "handle"} {
		perDirect(t, x.fixture, x.maker.User.UserID, action)
	}
	perDirect(t, x.fixture, x.account, "card_check")
	base := &mergedCard84Case{x: x, read: object{"personId": fmt.Sprint(b.ID)}, names: []string{a.DisplayName, b.DisplayName}}
	return &pairCards84{mergedCard84Case: base, a: a, b: b, merged: merged}
}

// change84 由主档提交一张新卡，另一位 HR 看过原照后核准，返回新的在用版。
func (c *pairCards84) change84(t *testing.T, number string) *ent.HcmPerProfile {
	t.Helper()
	x := c.x
	basis := x.reader.call(t, cardPath27+"basis", c.read, 200)
	photo, edition := x.cardPhoto27(t, c.b.ID)
	in := object{"personId": c.read["personId"], "requestId": rand.Text(), "basis": basis["basis"], "bank": "工商银行", "number": number,
		"holder": c.b.DisplayName, "photoId": fmt.Sprint(photo), "photoEdition": fmt.Sprint(edition), "reason": "本人换卡"}
	item := x.cardItem27(t, x.checker, c.read, x.reader.call(t, cardPath27+"submit", in, 200))
	x.viewCard27(t, item, c.read)
	require.Equal(t, "APPLIED", x.checker.call(t, cardPath27+"confirm", cardConfirm27(c.read, item), 200)["state"])
	// 核准后双方合计只能有这一张在用卡，两份工作各有一份用途。
	rows := c.active84()
	require.Len(t, rows, 1)
	require.Equal(t, c.b.ID, rows[0].PersonID)
	c.oneUse84(t, 2)
	return rows[0]
}

// active84 双方名下全部在用的整卡版本。
func (c *pairCards84) active84() []*ent.HcmPerProfile {
	return c.x.db.Client.HcmPerProfile.Query().Where(p.PersonIDIn(c.a.ID, c.b.ID), p.FieldCode("CARD"), p.ActiveUntilIsNil()).AllX(c.x.ctx)
}

// oneUse84 每份工作至多一份可用的工资卡用途，合计数由各案给出。
func (c *pairCards84) oneUse84(t *testing.T, total int) {
	t.Helper()
	x, now := c.x, time.Now().UTC().Add(time.Duration(c.x.offset.Load()))
	rows := x.db.Client.HcmPerRetention.Query().Where(r.ScopeKeyHasPrefix("profile:"), r.ScopeKeyHasSuffix(":CARD"), r.State("OPEN"),
		r.CompanyKeyIn("co1", "co2"), r.SubjectKeyIn(c.a.PersonKey, c.b.PersonKey), r.Or(r.UseUntilIsNil(), r.UseUntilGT(now))).AllX(x.ctx)
	seen := map[int64]bool{}
	for _, row := range rows {
		require.False(t, seen[*row.EmploymentID], "同一工作有两张现用卡")
		seen[*row.EmploymentID] = true
	}
	require.Len(t, rows, total)
}

// splitRequest84 只反向指向这一次合并。
func (c *pairCards84) splitRequest84() object {
	return object{"kind": "SPLIT", "fromNumber": c.b.PersonNo, "toNumber": c.a.PersonNo, "objectId": "a", "reason": "合成换卡后拆回",
		"requestId": rand.Text(), "mergeRevisionId": c.merged["revisionId"]}
}

// split84 先看清单上两边各用哪张，再双人核准拆开，旧版本逐条保持原样。
func (c *pairCards84) split84(t *testing.T, want object) {
	t.Helper()
	x, q := c.x, c.splitRequest84()
	before := x.db.Client.HcmPerProfile.Query().Where(p.FieldCode("CARD")).AllX(x.ctx)
	draft := x.reader.call(t, pairPath29+"open", q, 200)
	sheet := x.reader.call(t, pairPath29+"inspect", object{"caseId": draft["caseId"], "revisionId": draft["revisionId"]}, 200)
	require.Equal(t, want, cardPlan84(sheet))
	for _, number := range []string{oldCard84, newCard84, latestCard84} {
		require.NotContains(t, fmt.Sprint(sheet), number)
	}
	require.Equal(t, "APPLIED", pairApply29(t, x, q)["execution"])
	c.history84(t, before)
}

// endExtra84 只为报到搭的第二家公司临时上级没有工号和状态，改为昨天结束，当天才能打开名册。
func (c *mergedCard84Case) endExtra84(t *testing.T) {
	t.Helper()
	x := c.x
	extra := x.db.Client.HcmPerSegment.Query().Where(seg.SegmentNo("SUP-CO2")).OnlyX(x.ctx)
	if extra.ValidUntil != nil {
		return
	}
	day, err := time.Parse(time.DateOnly, x.today0037())
	require.NoError(t, err)
	// 工作和任职须同时结束，不留没有任职的工作。
	tx, err := x.db.Client.Tx(x.ctx)
	ensure(t, err)
	defer func() { _ = tx.Rollback() }()
	tx.HcmPerSegment.UpdateOneID(extra.ID).SetValidFrom(day.AddDate(0, 0, -1)).SetValidUntil(day).ExecX(x.ctx)
	tx.HcmPerEmployment.UpdateOneID(extra.EmploymentID).SetValidFrom(day.AddDate(0, 0, -1)).SetValidUntil(day).ExecX(x.ctx)
	ensure(t, tx.Commit())
}

// cardPlan84 清单只写新卡、原卡或待补，按永久档案号对应。
func cardPlan84(sheet object) object {
	plan := object{}
	for _, raw := range sheet["items"].([]any) {
		if item := raw.(object); item["category"] == "CARD" {
			plan[fmt.Sprint(item["recipient"])] = item["reference"]
		}
	}
	return plan
}

// history84 已有版本不删除，已关闭的起止、原件和来源都不改。
func (c *pairCards84) history84(t *testing.T, before []*ent.HcmPerProfile) {
	t.Helper()
	for _, old := range before {
		now := c.x.db.Client.HcmPerProfile.GetX(c.x.ctx, old.ID)
		require.Equal(t, old.PersonID, now.PersonID)
		require.Equal(t, old.SecretID, now.SecretID)
		require.Equal(t, old.RevisionID, now.RevisionID)
		require.Equal(t, old.ActiveUntil, now.ActiveUntil)
		require.Equal(t, old.Version, now.Version)
	}
}

// TestPER84SplitKeepsBoth 两边原来各有卡，换一次后拆开，主档用新卡，另一份恢复原卡。
func TestPER84SplitKeepsBoth(t *testing.T) {
	c := mergePair84(t, cardless84{})
	first := activePair29(c.x, c.a.ID, "CARD")
	next := c.change84(t, newCard84)
	c.split84(t, object{c.a.PersonNo: "ORIGINAL", c.b.PersonNo: "NEW"})
	require.Equal(t, oldCard84, c.number84(t, "co1"))
	require.Equal(t, newCard84, c.number84(t, "co2"))
	// 恢复另立一版，沿用自己原来的密文。
	restored := activePair29(c.x, c.a.ID, "CARD")
	require.NotEqual(t, first.ID, restored.ID)
	require.Equal(t, *first.SecretID, *restored.SecretID)
	require.Equal(t, next.ID, activePair29(c.x, c.b.ID, "CARD").ID)
	c.oneUse84(t, 2)
	c.remind84(t, "请核对两边的工资卡")
}

// remind84 经办在我发起的、核准人在已办里，都能在这张拆回单上看到提醒。
func (c *pairCards84) remind84(t *testing.T, want string) {
	t.Helper()
	for tab, f := range map[string]*fixture{"mine": c.x.reader, "handled": c.x.checker} {
		seen, found := "", false
		page := f.call(t, approvalPath+"desk", object{"tab": tab}, 200)
		for _, raw := range page["items"].([]any) {
			item := raw.(object)
			if item["documentKind"] != "SPLIT" {
				continue
			}
			found = true
			// 没有提醒时接口不返回这一项。
			if item["situation"] != nil {
				seen = fmt.Sprint(item["situation"])
			}
		}
		require.True(t, found, tab)
		require.Equal(t, want, seen, tab)
	}
}

// TestPER84SplitAfterTwoChanges 换过两次，恢复的仍是合并前那张，不是中间的。
func TestPER84SplitAfterTwoChanges(t *testing.T) {
	c := mergePair84(t, cardless84{})
	c.change84(t, newCard84)
	c.change84(t, latestCard84)
	require.Equal(t, latestCard84, c.number84(t, "co1"))
	c.split84(t, object{c.a.PersonNo: "ORIGINAL", c.b.PersonNo: "NEW"})
	require.Equal(t, oldCard84, c.number84(t, "co1"))
	require.Equal(t, latestCard84, c.number84(t, "co2"))
	c.oneUse84(t, 2)
}

// TestPER84SplitWithoutOriginal 拆出去的那份合并前没有卡，拆开后待补，不能得到新卡。
func TestPER84SplitWithoutOriginal(t *testing.T) {
	c := mergePair84(t, cardless84{from: true})
	c.change84(t, newCard84)
	require.Equal(t, newCard84, c.number84(t, "co1"))
	c.split84(t, object{c.a.PersonNo: "MISSING", c.b.PersonNo: "NEW"})
	require.Empty(t, c.number84(t, "co1"))
	require.Equal(t, newCard84, c.number84(t, "co2"))
	c.oneUse84(t, 1)
}

// TestPER84SplitPurgedOriginal 换卡以后原卡已清除，拆开不恢复，按待补处理。
func TestPER84SplitPurgedOriginal(t *testing.T) {
	c := mergePair84(t, cardless84{})
	first := activePair29(c.x, c.a.ID, "CARD")
	c.change84(t, newCard84)
	expirePair29(t, c.x, *first.SecretID)
	c.split84(t, object{c.a.PersonNo: "MISSING", c.b.PersonNo: "NEW"})
	require.Empty(t, c.number84(t, "co1"))
	require.Equal(t, newCard84, c.number84(t, "co2"))
	require.Len(t, c.active84(), 1)
	c.oneUse84(t, 1)
}

// TestPER84SplitCarried 合并时只有被并方有卡并转入主档，换卡后拆开仍各归各的。
func TestPER84SplitCarried(t *testing.T) {
	c := mergePair84(t, cardless84{to: true})
	c.change84(t, newCard84)
	require.Equal(t, newCard84, c.number84(t, "co1"))
	require.Equal(t, newCard84, c.number84(t, "co2"))
	c.split84(t, object{c.a.PersonNo: "ORIGINAL", c.b.PersonNo: "NEW"})
	require.Equal(t, oldCard84, c.number84(t, "co1"))
	require.Equal(t, newCard84, c.number84(t, "co2"))
	c.oneUse84(t, 2)
}

// TestPER84SplitFirstCard 合并前两边都没有卡，合并后才补的卡留给主档。
func TestPER84SplitFirstCard(t *testing.T) {
	c := mergePair84(t, cardless84{from: true, to: true})
	c.change84(t, newCard84)
	c.split84(t, object{c.a.PersonNo: "MISSING", c.b.PersonNo: "NEW"})
	require.Empty(t, c.number84(t, "co1"))
	require.Equal(t, newCard84, c.number84(t, "co2"))
	c.oneUse84(t, 1)
}

// TestPER84CarriedCardDetail 只有被并方有卡时，合并后名册照常打开，原公司显示原卡，另一家仍待补。
func TestPER84CarriedCardDetail(t *testing.T) {
	c := mergePair84(t, cardless84{to: true})
	require.Equal(t, oldCard84, c.number84(t, "co1"))
	require.Empty(t, c.number84(t, "co2"))
	c.oneUse84(t, 1)
}

// TestPER84SplitUnchanged 合并后没换过卡，拆开沿用原来的结果，清单和工作台都不出现换卡提醒。
func TestPER84SplitUnchanged(t *testing.T) {
	c := mergePair84(t, cardless84{})
	c.split84(t, object{})
	require.Equal(t, oldCard84, c.number84(t, "co1"))
	require.Equal(t, oldCard84, c.number84(t, "co2"))
	c.remind84(t, "")
}

// TestPER84SplitPhoneRefused 换卡以外又改过手机号，仍不能直接拆开，双方资料不变。
func TestPER84SplitPhoneRefused(t *testing.T) {
	c := mergePair84(t, cardless84{})
	c.change84(t, newCard84)
	c.phone84(t)
	draft := c.x.reader.call(t, pairPath29+"open", c.splitRequest84(), 200)
	target := object{"caseId": draft["caseId"], "revisionId": draft["revisionId"]}
	c.x.reader.call(t, pairPath29+"inspect", target, 409)
	require.Equal(t, "MERGED", c.x.db.Client.HcmPerPerson.GetX(c.x.ctx, c.a.ID).State)
	require.Len(t, c.active84(), 1)
}
