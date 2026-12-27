// 单卡归根与撤销必须沿同一密文，不允许复活已清现值或改变原主。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"testing"
)

// singlePair29 两个真实入职件中保留人原卡已清，只有被合并人仍有在用卡。
func singlePair29(t *testing.T, x *formal0037) (*ent.HcmPerPerson, *ent.HcmPerPerson, object) {
	t.Helper()
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	expirePair29(t, x, *activePair29(x, b.ID, "CARD").SecretID)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成卡归属", "requestId": rand.Text()}
	return a, b, q
}

// TestPER0029FormalOnlyCard 仅转出方有卡，核准后结束其现值并沿用该份，拆回还原原主。
func TestPER0029FormalOnlyCard(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a, b, q := singlePair29(t, x)
	orig := activePair29(x, a.ID, "CARD")
	before := pairCardUse29(x, orig)
	merged := pairApply29(t, x, q)
	require.Equal(t, "APPLIED", merged["execution"])
	require.NotNil(t, x.db.Client.HcmPerProfile.GetX(x.ctx, orig.ID).ActiveUntil)
	moved := activePair29(x, b.ID, "CARD")
	require.Equal(t, *orig.SecretID, *moved.SecretID)
	require.Equal(t, a.ID, *x.db.Client.HcmPerSecret.GetX(x.ctx, *orig.SecretID).PersonID)
	during := pairCardUse29(x, moved)
	sameUse29(t, before, during)
	transferAudit29(t, x, orig, moved)
	// 原主有新现值，原密文与清除用途不重复生成。
	split := object{"kind": "SPLIT", "fromNumber": b.PersonNo, "toNumber": a.PersonNo, "objectId": "a", "reason": "合成卡拆回", "requestId": rand.Text(), "mergeRevisionId": merged["revisionId"]}
	require.Equal(t, "APPLIED", pairApply29(t, x, split)["execution"])
	require.NotNil(t, x.db.Client.HcmPerProfile.GetX(x.ctx, moved.ID).ActiveUntil)
	restored := activePair29(x, a.ID, "CARD")
	require.Equal(t, *orig.SecretID, *restored.SecretID)
	sameUse29(t, during, pairCardUse29(x, restored))
	require.Zero(t, x.db.Client.HcmPerProfile.Query().Where(p.PersonID(b.ID), p.ActiveUntilIsNil(), p.FieldCode("CARD")).CountX(x.ctx))
}
