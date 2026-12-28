// 0068 正式入职并发起改期后，只备份当前事实，隔离重建后核原号和授权。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"
)

// TestPER0068FormalBalance 从开户、本人填报、识别核验和审批看证走到改期待办。
func TestPER0068FormalBalance(t *testing.T) {
	x, v, original := rescheduleApproved41(t)
	q := object{"caseId": fmt.Sprint(original.CaseID), "revisionId": fmt.Sprint(original.RevisionID),
		"day": original.EffectiveOn.AddDate(0, 0, -1).Format(time.DateOnly), "reason": "隔离改期复核", "requestId": rand.Text()}
	out := v.reader.call(t, "enterprise-personnel-reschedule/submit", q, 200)
	x.checkDateSubmit41(t, v, q, out)
	r := freeze68(t, x.fixture)
	before := r.formal68()
	snapshot := r.backup()
	defer clear(snapshot)
	// 原库没有后续新写。恢复当前快照后原受理只能回查，不得再派任务。
	r.restore(snapshot)
	x.checkDateSubmit41(t, v, q, out)
	if before != r.formal68() {
		t.Fatal("恢复重放改变正式账面")
	}
	r.same(r.mark("正式改期恢复并核对受理"))
}

// formal68 独立检查正式链每个环节均有实际样本，整行按主键排序核对，不输出原文。
func (r *run68) formal68() string {
	const stmt = `WITH rows AS (
 SELECT 'account' k,id,to_jsonb(a) v FROM hcm_per_activation a
 UNION ALL SELECT 'recognition',id,to_jsonb(a) FROM hcm_per_recognition a
 UNION ALL SELECT 'review',id,to_jsonb(a) FROM hcm_per_review a
 UNION ALL SELECT 'view',id,to_jsonb(a) FROM hcm_per_view_log a
 UNION ALL SELECT 'task',id,to_jsonb(a) FROM hcm_task a WHERE state='OPEN'
 UNION ALL SELECT 'command',id,to_jsonb(a) FROM hcm_command a
 UNION ALL SELECT 'event',id,to_jsonb(a) FROM hcm_event a
 ) SELECT count(DISTINCT k),encode(sha256(convert_to(jsonb_agg(jsonb_build_array(k,v) ORDER BY k,id)::text,'UTF8')),'hex') FROM rows`
	var digest string
	var kinds int
	ensure(r.t, r.db.QueryRowContext(r.t.Context(), stmt).Scan(&kinds, &digest))
	if kinds != 7 || len(digest) != 64 {
		r.t.Fatal("正式盘点缺少样本", kinds)
	}
	return digest
}
