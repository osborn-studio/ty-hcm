//go:build perload

// 额外样本与性能计时库分开。只在脚本的小样本模式或显式测试中调用。
package localdb

import (
	"context"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/per"
)

// seedMixed69 复用小样本的空模式保护。3 月 1 日有兼岗、支援、已离职及已提交入职单。
func seedMixed69(ctx context.Context, d *Database) error {
	tx, e := d.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer cleanup.Finish(tx.Rollback)
	if e = loadScale69(false).insert(ctx, tx); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, mixed69); e != nil {
		return e
	}
	return tx.Commit()
}

// mixed69 兼职另计份额，支援沿用原段，待入职只建送审单，不预造正式工号。
const mixed69 = `
INSERT INTO hcm_per_segment
(tenant_id,origin_book_id,revision_id,segment_no,employment_id,kind,org_id,worksite_key,site_zone,
 position_key,share_key,fte,quota_key,occupancy_key,pay_group,payor_key,currency,proof_ref,valid_from,parent_id)
SELECT 1,1,revision_id,'SYN-EXTRA-'||employment_id,employment_id,
 CASE WHEN employment_id=1 THEN 'PART_TIME' ELSE 'SECONDMENT' END,4003,'SYN-3','Asia/Shanghai',
 'SYN-OTHER',CASE WHEN employment_id=1 THEN 'SYN-PART' ELSE share_key END,
 CASE WHEN employment_id=1 THEN '0.25' ELSE fte END,'SYN-EXTRA-Q','SYN-EXTRA-O-'||employment_id,
 pay_group,payor_key,currency,'SYN-PROOF-'||employment_id,'2028-03-01',CASE WHEN employment_id=2 THEN id END
 FROM hcm_per_segment WHERE tenant_id=1 AND kind='PRIMARY' AND valid_until IS NULL AND employment_id IN (1,2);
UPDATE hcm_per_segment SET valid_until='2028-03-01' WHERE tenant_id=1 AND employment_id=6 AND valid_until IS NULL;
UPDATE hcm_per_term SET valid_until='2028-03-01' WHERE tenant_id=1 AND employment_id=6;
UPDATE hcm_per_employment SET valid_until='2028-03-01',exit_ref='SYN-EXIT' WHERE tenant_id=1 AND id=6;
INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key) VALUES (7,1,1,'PER','SYN-OBJ-7','SYN-CO');
INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload,
 subject_key,business_date,approval_state,submitted_at,snapshot,flow_rule_id,submitter_binding_id,accept_no,current_step)
VALUES (7,1,1,7,1,1,1,'entry','v1','{}','SYN-P-7','2028-03-05','PENDING','2028-02-28 00:00Z',
 '{"synthetic":true}',1,1,'SYN-N-7',1);`

// mixedView69 只读额外样本，核对支援的原份额和兼岗自己的份额。
const mixedView69 = `SELECT s.id,p.person_key,e.employment_no,s.segment_no,s.kind,e.hired_on::text,
 s.valid_from::text,coalesce(s.valid_until::text,''),coalesce((e.valid_until-1)::text,''),e.exit_ref IS NOT NULL,s.worksite_key
 FROM hcm_per_segment s JOIN hcm_per_employment e ON e.tenant_id=s.tenant_id AND e.id=s.employment_id
 JOIN hcm_per_person p ON p.tenant_id=e.tenant_id AND p.id=e.person_id
 LEFT JOIN hcm_per_segment m ON m.tenant_id=s.tenant_id AND m.id=s.parent_id
 WHERE s.tenant_id=1 AND s.valid_from>='2028-02-29' AND s.replaced_by IS NULL AND
 (s.kind='PRIMARY' OR (s.kind='SECONDMENT' AND (m.share_key,m.fte,m.employment_id)=(s.share_key,s.fte,s.employment_id))
 OR (s.kind='PART_TIME' AND s.share_key='SYN-PART' AND s.fte::numeric=0.25))
 UNION ALL SELECT id,subject_key,'','','ENTRY',business_date::text,'2028-02-28','','',false,'SYN-3'
 FROM hcm_revision WHERE tenant_id=1 AND form_key='entry' AND approval_state='PENDING' AND submitted_at IS NOT NULL`

// mixedWorks69 不把预期分类直接作为读取结果，统一由 0061 判定。
func mixedWorks69(ctx context.Context, d *Database) ([]per.DailyWork, error) {
	rows, e := d.db.QueryContext(ctx, mixedView69)
	if e != nil {
		return nil, e
	}
	defer cleanup.Finish(rows.Close)
	var all []per.DailyWork
	// 逐行还原同一合成快照，不在循环中另查人员资料。
	for rows.Next() {
		w := per.DailyWork{CompanyID: 1}
		var store string
		if e = rows.Scan(&w.ID, &w.Root, &w.Job, &w.Segment, &w.Kind, &w.Entry, &w.From, &w.Until, &w.LastDay, &w.Confirmed, &store); e != nil {
			return nil, e
		}
		w.Fields = map[string]string{"store": store}
		if w.Kind == "ENTRY" {
			w.Valid, w.Submitted, w.Progress = true, true, "APPROVING"
		}
		all = append(all, w)
	}
	return all, rows.Err()
}
