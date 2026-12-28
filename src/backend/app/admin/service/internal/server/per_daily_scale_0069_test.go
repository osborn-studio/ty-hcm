//go:build perload

// 正式名册容量只在 OpenTest 的空白随机模式中装配，沿用首人真实生效依据。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// seedDaily69 以一名正式启用员工为基准，补齐百店万人，每店四百段历史和一百段当前。
func seedDaily69(t *testing.T, x *formal0037) {
	t.Helper()
	db := x.db.MaintenanceSQL()
	tx, err := db.BeginTx(x.ctx, nil)
	ensure(t, err)
	defer func() { _ = tx.Rollback() }()
	// 只允许单一首店样本，不能误写其他账套。
	var ok bool
	ensure(t, tx.QueryRowContext(x.ctx, `SELECT current_database()='plat_test' AND current_schema() ~ '^plat_[a-z0-9]+$'
 AND (SELECT count(*)=1 AND min(org_id)=4001 FROM hcm_per_segment) AND (SELECT count(*)=1 FROM hcm_per_person)`).Scan(&ok))
	require.True(t, ok)
	// 全部是固定集合语句，不逐人查写。
	for _, q := range []string{shopsDaily69, peopleDaily69, jobsDaily69, numbersDaily69, ownersDaily69, termsDaily69, segmentsDaily69} {
		_, err = tx.ExecContext(x.ctx, q)
		ensure(t, err)
	}
	ensure(t, tx.Commit())
	checkScale69(t, x)
}

// checkScale69 每店一百人、五百段，当日各一百条在职记录。
func checkScale69(t *testing.T, x *formal0037) {
	t.Helper()
	var stores int
	const q = `SELECT count(*) FROM (SELECT org_id FROM hcm_per_segment GROUP BY org_id
 HAVING count(*)=500 AND count(distinct employment_id)=100 AND
 count(*) FILTER (WHERE valid_from <= $1::date AND (valid_until IS NULL OR valid_until>$1::date))=100) a`
	ensure(t, x.db.MaintenanceSQL().QueryRowContext(x.ctx, q, x.day).Scan(&stores))
	require.Equal(t, 100, stores)
	require.Equal(t, 10000, x.db.Client.HcmPerPerson.Query().CountX(x.ctx))
	require.Equal(t, 50000, x.db.Client.HcmPerSegment.Query().CountX(x.ctx))
}

// shopsDaily69 避开原第二店及既有目录，用独立编码补齐其余门店。
const shopsDaily69 = `INSERT INTO sys_org_units(id,tenant_id,parent_id,path,name,code,type,status,timezone)
 SELECT 5000+n,tenant_id,parent_id,path||'/L'||n,'合成店'||n,'L'||n,type,status,timezone
 FROM sys_org_units CROSS JOIN generate_series(1,99)n WHERE id=4001;
 INSERT INTO hcm_org_version(tenant_id,org_id,parent_id,kind,name,code,status,valid_from,effective_at,approval_id,actor_id,evidence,applied_at)
 SELECT tenant_id,5000+n,parent_id,kind,'合成店'||n,'L'||n,status,valid_from,effective_at,'load-'||n,actor_id,evidence,applied_at
 FROM hcm_org_version CROSS JOIN generate_series(1,99)n WHERE org_id=4001`

// peopleDaily69 首人之外生成独立合成档案。
const peopleDaily69 = `INSERT INTO hcm_per_person(tenant_id,origin_book_id,revision_id,person_key,person_no,display_name,state,proof_ref)
 SELECT tenant_id,origin_book_id,revision_id,'load-'||n,'P'||(10000+n),'合成职员'||n,state,'proof-'||n
 FROM hcm_per_person CROSS JOIN generate_series(1,9999)n`

// jobsDaily69 沿用同一公司和真实生效来源，历史段在原主职开始前连续衔接。
const jobsDaily69 = `INSERT INTO hcm_per_employment(tenant_id,origin_book_id,revision_id,employment_no,person_id,employer_key,relation_kind,relation_proof,last_event_id,valid_from,hired_on)
 SELECT p.tenant_id,p.origin_book_id,p.revision_id,'E'||p.person_no,p.id,j.employer_key,j.relation_kind,p.proof_ref,j.last_event_id,j.valid_from-CASE WHEN p.person_key='load-1' THEN 800 ELSE 400 END,j.hired_on
 FROM hcm_per_person p CROSS JOIN hcm_per_employment j WHERE p.person_key LIKE 'load-%'`

// numbersDaily69 工号保留前导零和超过浮点安全范围的十进制数字。
const numbersDaily69 = `INSERT INTO hcm_per_identifier(tenant_id,origin_book_id,revision_id,person_id,kind,namespace,source_key,value_key,proof_ref,valid_from)
 SELECT tenant_id,origin_book_id,revision_id,person_id,'STAFF',employer_key,'staff','0'||(9007199254740993+person_id)::text,relation_proof,valid_from
 FROM hcm_per_employment WHERE employment_no LIKE 'EP1%'`

// ownersDaily69 当前工号须同时有独立永久号主和工作使用期。
const ownersDaily69 = `INSERT INTO hcm_per_staff_owner(tenant_id,company_key,staff_no,subject_key,proof_key,revision_id)
 SELECT i.tenant_id,i.namespace,i.value_key,p.person_key,i.proof_ref,i.revision_id
 FROM hcm_per_identifier i JOIN hcm_per_person p ON p.id=i.person_id WHERE p.person_key LIKE 'load-%';
 INSERT INTO hcm_per_staff_use(tenant_id,company_key,person_id,employment_id,owner_id,identifier_id,role,valid_from,origin_book_id,revision_id)
 SELECT i.tenant_id,i.namespace,i.person_id,CASE WHEN v.role='WORK' THEN j.id END,o.id,i.id,v.role,j.valid_from,j.origin_book_id,j.revision_id
 FROM hcm_per_identifier i JOIN hcm_per_employment j ON j.person_id=i.person_id
 JOIN hcm_per_staff_owner o ON o.staff_no=i.value_key AND o.company_key=i.namespace
 CROSS JOIN (VALUES ('WORK'),('COMPANY')) v(role) WHERE j.employment_no LIKE 'EP1%'`

// termsDaily69 每份新增雇佣均有生效状态。
const termsDaily69 = `INSERT INTO hcm_per_term(tenant_id,origin_book_id,revision_id,employment_id,axis,value_key,proof_ref,valid_from)
 SELECT tenant_id,origin_book_id,revision_id,id,'STATUS','REGULAR',relation_proof,valid_from
 FROM hcm_per_employment WHERE employment_no LIKE 'EP1%'`

// segmentsDaily69 每百人分一店，保留首人原件，其四段历史配给首店第二人。
const segmentsDaily69 = `INSERT INTO hcm_per_segment(tenant_id,origin_book_id,revision_id,segment_no,employment_id,kind,org_id,worksite_key,site_zone,
 position_key,share_key,fte,quota_key,occupancy_key,pay_group,payor_key,currency,proof_ref,valid_from,valid_until)
 SELECT s.tenant_id,s.origin_book_id,s.revision_id,'L'||e.id||'-'||j,e.id,'PRIMARY',
 CASE WHEN e.n<100 THEN 4001 ELSE 5000+e.n/100 END,s.worksite_key,s.site_zone,s.position_key,s.share_key,s.fte,s.quota_key,
 'occ-'||e.id||'-'||j,s.pay_group,s.payor_key,s.currency,s.proof_ref,s.valid_from-(4-j)*100,
 CASE WHEN j<4 THEN s.valid_from-(3-j)*100 END
 FROM (SELECT j.id,substr(p.person_key,6)::int n FROM hcm_per_employment j JOIN hcm_per_person p ON j.person_id=p.id WHERE p.person_key LIKE 'load-%')e
 CROSS JOIN generate_series(CASE WHEN e.n=1 THEN -4 ELSE 0 END,4)j CROSS JOIN hcm_per_segment s`
