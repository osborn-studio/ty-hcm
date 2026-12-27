// 数据库反例以正式建档和真实合并为基准，只在会回滚的事务里尝试不合规引用。
package server_test

import (
	"crypto/rand"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/per"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
)

// rejectedPair29 其他主档、错误修订和旧版引用必须由归属保护本身拒绝。
type rejectedPair29 struct {
	source    *ent.HcmPerProfile // 原主资料
	recipient int64              // 目标人
	revision  int64              // 本次指向的修订
	unused    bool               // 同一人的另一份未采用密文
}

// reject 以合法时间和空出的现值期间排除无关约束拒绝，不提交测试事务。
func (c rejectedPair29) reject(t *testing.T, x *formal0037) {
	t.Helper()
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	row := c.source
	at := row.ActiveFrom.Add(48 * time.Hour)
	// 先关闭双方同项现值，防止区间排他先于归属保护拒绝。
	_, err = tx.HcmPerProfile.Update().Where(p.PersonIDIn(row.PersonID, c.recipient), p.FieldCode(row.FieldCode), p.ActiveUntilIsNil()).SetActiveUntil(at).AddVersion(1).Save(x.ctx)
	require.NoError(t, err)
	secret := *row.SecretID
	if c.unused {
		secret = c.other(t, x, tx)
	}
	err = tx.HcmPerProfile.Create().SetTenantID(row.TenantID).SetPersonID(c.recipient).SetFieldCode(row.FieldCode).
		SetSecretID(secret).SetActiveFrom(at).SetEdition(row.Edition + 100).SetCommandID(row.CommandID).SetRevisionID(c.revision).Exec(x.ctx)
	if err == nil || !strings.Contains(err.Error(), "PER_PROFILE_OWNER") {
		t.Fatalf("未按跨主引用保护拒绝，字段 %s，修订 %d，错误类别 %T", row.FieldCode, c.revision, err)
	}
}

// other 同一原主还有未采用的卡材料，不能张冠李戴。
func (c rejectedPair29) other(t *testing.T, x *formal0037, tx *ent.Tx) int64 {
	t.Helper()
	u := data.SecretUse{Tenant: c.source.TenantID, Book: 1, Command: c.source.CommandID, Person: c.source.PersonID, Company: "co1", Scope: rand.Text(), Subject: "档案核实"}
	ref, err := x.store.Write(x.ctx, tx, data.SecretWrite{Use: u, Item: "CARD", Plain: []byte("合成未采用的卡")})
	require.NoError(t, err)
	return ref.ID
}

// TestPER0029FormalCardGuard 即使已为本人建档，核准合并以外的跨主引用仍不得写入。
func TestPER0029FormalCardGuard(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	orig := activePair29(x, a.ID, "CARD")
	c := rejectedPair29{source: orig, recipient: b.ID, revision: *orig.RevisionID}
	c.reject(t, x)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成引用核验", "requestId": rand.Text()}
	draft := x.reader.call(t, pairPath29+"open", q, 200)
	// 送审中与已批未派发均不能提前共享。
	rev, err := per.RecordID(draft["revisionId"].(string))
	require.NoError(t, err)
	c.revision = rev
	sent := pairReview29(t, x.reader, draft, "SUBMIT")
	c.reject(t, x)
	ap := pairReview29(t, x.checker, sent, "APPROVE")
	c.reject(t, x)
	require.Equal(t, "APPLIED", approvalConfirm(t, x.checker, entryAction(ap, "DISPATCH"))["execution"])
	c.afterMerge(t, x, a, b)
}

// afterMerge 未参与、方向反转、并非在用版本、其他资料以及已撤销的合并均不可用。
func (c rejectedPair29) afterMerge(t *testing.T, x *formal0037, a, b *ent.HcmPerPerson) {
	t.Helper()
	other := x.db.Client.HcmPerPerson.Query().Where(person.IDNotIn(a.ID, b.ID), person.TenantID(a.TenantID)).OnlyX(x.ctx)
	rejectedPair29{source: activePair29(x, other.ID, "CARD"), recipient: b.ID, revision: c.revision}.reject(t, x)
	rejectedPair29{source: activePair29(x, b.ID, "CARD"), recipient: a.ID, revision: c.revision}.reject(t, x)
	invalid := c
	invalid.unused = true
	invalid.reject(t, x)
	// 其他资料的用途不能通过卡片引用例外扩大。
	for _, field := range []string{"ID", "PHONE", "NAME"} {
		rejectedPair29{source: activePair29(x, a.ID, field), recipient: b.ID, revision: c.revision}.reject(t, x)
	}
	q := object{"kind": "SPLIT", "fromNumber": b.PersonNo, "toNumber": a.PersonNo, "objectId": "a", "reason": "合成撤销", "requestId": rand.Text(), "mergeRevisionId": fmt.Sprint(c.revision)}
	require.Equal(t, "APPLIED", pairApply29(t, x, q)["execution"])
	c.reject(t, x)
}
