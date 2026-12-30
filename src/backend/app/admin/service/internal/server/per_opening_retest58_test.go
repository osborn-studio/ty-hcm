// 事项 58 通过正式在职名单接口验证同名分组、逐人核准、证件归属与重传。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
)

// TestPER58OpeningNames 同一文件两名同名异证员工必须各自完成独立核准。
func TestPER58OpeningNames(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	q := pageOpeningFile(t, x, openingNameRow60("合成上级", "0009", "000099"))
	sent := submitNames58(t, x, q)
	// 按页面倒序逐位签署，每一笔只采用当前人组。
	for index, row := range []object{sent[1], sent[0]} {
		check := openingCheck60(row)
		x.reader.call(t, openingPath60+"review", check, 403)
		got := x.checker.call(t, openingPath60+"review", check, 200)
		require.Equal(t, "APPLIED", got["state"])
		require.Equal(t, got, x.checker.call(t, openingPath60+"review", check, 200))
		require.Equal(t, index+1, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
	}
	assertOpeningPair58(t, x)
	replayOpeningPair58(t, x, q, sent)
}

// submitNames58 保留原始文件和预检范围，核对前不得建立人员。
func submitNames58(t *testing.T, x *formal0037, q object) []object {
	t.Helper()
	got := x.reader.call(t, openingPath60+"preview", q, 200)
	require.Equal(t, float64(2), got["eligible"])
	q["snapshot"] = got["snapshot"]
	var sent []object
	for _, row := range got["eligibleRows"].([]any) {
		q["firstRow"] = row
		entry := x.reader.call(t, openingPath60+"submit", q, 200)
		require.Equal(t, "PENDING", entry["state"])
		sent = append(sent, entry)
	}
	require.Len(t, sent, 2)
	require.Zero(t, x.db.Client.HcmPerPerson.Query().CountX(x.ctx))
	return sent
}

// assertOpeningPair58 证件、工号和卡均须落回各自的员工。
func assertOpeningPair58(t *testing.T, x *formal0037) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	require.Equal(t, 2, db.HcmPerPerson.Query().CountX(ctx))
	require.Equal(t, 2, db.HcmPerProfile.Query().Where(hcmperprofile.FieldCode("CARD")).CountX(ctx))
	// 用证件独立核对工号归属，不能将同名的人合并。
	links := map[string]int64{}
	for _, r := range db.HcmPerIdentifier.Query().AllX(ctx) {
		links[r.ValueKey] = r.PersonID
	}
	other, err := x.store.Keys.DocumentMarker("OTHER", []byte("000099"))
	require.NoError(t, err)
	require.Len(t, links, 4)
	require.NotEqual(t, links["0008"], links["0009"])
	require.Equal(t, links["0008"], links[markerRef60(t, x)])
	require.Equal(t, links["0009"], links[other])
}

// replayOpeningPair58 同命令重放取得原回执，换请求号重传不能新增一组。
func replayOpeningPair58(t *testing.T, x *formal0037, q object, sent []object) {
	t.Helper()
	before := residueRows60(x)
	for n, row := range sent {
		q["firstRow"] = float64(n + 2)
		require.Equal(t, row, x.reader.call(t, openingPath60+"submit", q, 200))
	}
	// 新请求重新预检，即使文件格式仍合格也不能重复登记。
	q = openingRequest60("rule-HISTORY", q["content"].(string))
	got := x.reader.call(t, openingPath60+"preview", q, 200)
	q["snapshot"] = got["snapshot"]
	for _, row := range got["eligibleRows"].([]any) {
		q["firstRow"] = row
		x.reader.call(t, openingPath60+"submit", q, 409)
	}
	require.Equal(t, before, residueRows60(x))
	assertOpeningPair58(t, x)
}

// TestPER58OpeningRetained 缺现值但仍有有效证件归属时，原号不能拿来换证。
func TestPER58OpeningRetained(t *testing.T) {
	x, job := prepareMissing60(t, "ID")
	before := residueRows60(x)
	row := missingRow60()
	row[3] = "000099"
	q := openingRequest60("rule-HISTORY", supplementFile60(t, row))
	out := x.reader.call(t, openingPath60+"preview", q, 200)
	require.Equal(t, "INVALID", out["state"])
	require.Equal(t, before, residueRows60(x))
	// 原证件归属仍在，补交正确号码后只恢复缺失现值。
	beforeID := x.db.Client.HcmPerIdentifier.Query().Where(id.Kind("VERIFIED")).OnlyIDX(x.ctx)
	sent := submitSupplement60(t, x, supplementFile60(t, missingRow60()))
	reviewSupplement60(t, x, sent)
	require.Equal(t, beforeID, x.db.Client.HcmPerIdentifier.Query().Where(id.Kind("VERIFIED")).OnlyIDX(x.ctx))
	x.assertFieldRef60(t, job.PersonID, "ID", markerRef60(t, x))
}

// TestPER58OpeningEntryFirst 使用正式入职的现档和原号，乙发单后甲仍可预检但不可送核。
func TestPER58OpeningEntryFirst(t *testing.T) {
	x := startFormal0037(t)
	job := x.employ0037(t, formalApplicant0037{})
	p := x.person
	original := x.db.Client.HcmPerIdentifier.Query().Where(id.Kind("STAFF"), id.PersonID(job.PersonID)).OnlyX(x.ctx)
	row := missingRow60()
	row[0], row[1], row[2], row[3], row[4] = p.Name, p.Phone, "居民身份证", p.Identity, original.ValueKey
	row[12], row[13] = p.Bank, p.Card
	// 当前乙单在填写，不能靠甲单预检失败冒充互斥通过。
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: job.PersonID})
	d := x.register0037(t)
	require.Equal(t, &job.PersonID, d.PersonID)
	q := openingRequest60("rule-HISTORY", supplementFile60(t, row))
	out := x.reader.call(t, openingPath60+"preview", q, 200)
	require.Equal(t, "ELIGIBLE", out["state"])
	q["snapshot"] = out["snapshot"]
	before := residueRows60(x)
	x.reader.call(t, openingPath60+"submit", q, 409)
	require.Equal(t, before, residueRows60(x))
}

// TestPER58OpeningLegacy 缺证件和归属的原号主只能在独立核对后取得标记。
func TestPER58OpeningLegacy(t *testing.T) {
	x := startFormal0037(t)
	job := legacyOpening60(t, x)
	removeProfiles60(t, x, job.PersonID, "ID")
	sent := submitSupplement60(t, x, supplementFile60(t, missingRow60()))
	db, ctx := x.db.Client, x.ctx
	require.Zero(t, db.HcmPerIdentifier.Query().Where(id.Kind("VERIFIED")).CountX(ctx))
	// 同一次批准重放也只能登记一个人、一条工作和一份证件归属。
	reviewSupplement60(t, x, sent)
	require.Equal(t, job.PersonID, db.HcmPerPerson.Query().OnlyIDX(ctx))
	require.Equal(t, job.ID, db.HcmPerEmployment.Query().OnlyIDX(ctx))
	assertFirst := db.HcmPerIdentifier.Query().Where(id.Kind("VERIFIED")).OnlyX(ctx)
	require.Equal(t, job.PersonID, assertFirst.PersonID)
	require.Equal(t, markerRef60(t, x), assertFirst.ValueKey)
	require.Equal(t, x.openingRevision60(t, sent), assertFirst.RevisionID)
}
