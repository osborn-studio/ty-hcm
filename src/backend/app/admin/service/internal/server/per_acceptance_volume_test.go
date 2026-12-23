//go:build perlive && linux

// 本文件只在本轮 Linux 隔离库装配万人名册并验证真实 HTTP 回读。
package server_test

import (
	"database/sql"
	"fmt"
	// 字符串检查只用于识别本轮随机模式，不处理连接凭据。
	"strings"
	"testing"

	// 关闭查询结果沿用项目统一清理工具。
	"go-wind-admin/app/admin/service/internal/cleanup"
)

// TestPERAcceptanceVolume 核对万人装配、首店分布和原账号真实名册详情。
func TestPERAcceptanceVolume(t *testing.T) {
	a, spec := perLabVolume(t)
	// 列表和详情必须复用真实入职时的原授权账号。
	perLabVolumeHTTP(t, a, spec)
}

// perLabVolume 先完成真实入职，再在同一随机模式批量扩展合成数据。
func perLabVolume(t *testing.T) (*approvalEnv, object) {
	t.Helper()
	_ = perLabDSN(t)
	a, spec := liveRoster(t)
	day, ok := spec["arrivalDate"].(string)
	// 未显式取得真实业务日时拒绝生成任何批量数据。
	if !ok || day == "" {
		t.Fatal("真实入职样本缺少到岗日")
	}
	db := perLabVolumeDB(t)
	perLabVolumeFill(t, db, day)
	perLabVolumeTotals(t, db)
	perLabVolumeStores(t, db, day)
	return a, spec
}

// perLabVolumeDB 通过既有安全校验打开同一随机模式并核对原首人。
func perLabVolumeDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("postgres", perLabDSN(t))
	ensure(t, err)
	t.Cleanup(func() { _ = db.Close() })
	var schema string
	var original, people int
	query := "SELECT current_schema(),COUNT(*) FILTER (WHERE person_no=$1),COUNT(*) FROM hcm_per_person"
	ensure(t, db.QueryRowContext(t.Context(), query, "P0007").Scan(&schema, &original, &people))
	// 真实入职后随机模式中只能存在原首人，防止误扩其他数据。
	if !strings.HasPrefix(schema, "per_") || original != 1 || people != 1 {
		t.Fatal("当前模式不是仅含原首人的本轮随机人员模式")
	}
	return db
}

// perLabVolumeFill 在同一事务内装配，提交时完整执行全部延迟约束触发器。
func perLabVolumeFill(t *testing.T, db *sql.DB, day string) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	ensure(t, err)
	committed := false
	// 任一装配或核量前置步骤失败时回滚整批合成数据。
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	perLabVolumeDirectories(t, tx)
	perLabVolumePeople(t, tx, day)
	ensure(t, tx.Commit())
	committed = true
}

// perLabVolumeDirectories 批量补齐门店、组织核准版本及岗位引用。
func perLabVolumeDirectories(t *testing.T, tx *sql.Tx) {
	t.Helper()
	// 每步均为集合写入，不在循环中逐店访问数据库。
	perLabVolumeExec(t, tx, perLabVolumeOrgSQL)
	perLabVolumeExec(t, tx, perLabVolumeVersionSQL)
	perLabVolumeExec(t, tx, perLabVolumePositionSQL)
}

// perLabVolumePeople 批量补齐人员、号码、雇佣、五段及当日状态。
func perLabVolumePeople(t *testing.T, tx *sql.Tx, day string) {
	t.Helper()
	perLabVolumeExec(t, tx, perLabVolumePersonSQL)
	perLabVolumeExec(t, tx, perLabVolumeIdentifierSQL)
	perLabVolumeExec(t, tx, perLabVolumeEmploymentSQL, day)
	// 原首人的历史段和其余人员的五段共用同一到岗日边界。
	perLabVolumeExec(t, tx, perLabVolumeOriginalSQL, day)
	perLabVolumeExec(t, tx, perLabVolumeHistorySQL, day)
	perLabVolumeExec(t, tx, perLabVolumeSegmentSQL, day)
	perLabVolumeExec(t, tx, perLabVolumeTermSQL, day)
	perLabVolumeExec(t, tx, perLabVolumeCounterSQL)
}

// perLabVolumeExec 执行固定参数化集合 SQL，不记录连接或敏感内容。
func perLabVolumeExec(t *testing.T, tx *sql.Tx, query string, args ...any) {
	t.Helper()
	_, err := tx.ExecContext(t.Context(), query, args...)
	ensure(t, err)
}

// perLabVolumeTotals 核对人员、雇佣、任职段、号码和状态的精确总量。
func perLabVolumeTotals(t *testing.T, db *sql.DB) {
	t.Helper()
	var people, employments, segments, identifiers, terms int
	query := `SELECT
		(SELECT COUNT(*) FROM hcm_per_person),
		(SELECT COUNT(*) FROM hcm_per_employment),
		-- 每个任职段及号码均保留原修订和核准引用。
		(SELECT COUNT(*) FROM hcm_per_segment),
		(SELECT COUNT(*) FROM hcm_per_identifier),
		(SELECT COUNT(*) FROM hcm_per_term WHERE axis='STATUS')`
	row := db.QueryRowContext(t.Context(), query)
	ensure(t, row.Scan(&people, &employments, &segments, &identifiers, &terms))
	// 首人已有三类号码，其余人员各复制三类号码。
	if people != 10000 || employments != 10000 || segments != 50000 || identifiers != 30000 || terms != 10000 {
		t.Fatal("万人名册总量或必要引用数量不符")
	}
}

// perLabVolumeStores 一次查询核对 100 店各自的总量与当日可见量。
func perLabVolumeStores(t *testing.T, db *sql.DB, day string) {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), perLabVolumeDistributionSQL, day)
	ensure(t, err)
	defer cleanup.Finish(rows.Close)
	seen := 0
	// 逐行只扫描已批量返回的统计，不在循环中查询数据库。
	for rows.Next() {
		perLabVolumeStoreRow(t, rows, seen)
		seen++
	}
	ensure(t, rows.Err())
	if seen != 100 {
		t.Fatal("门店分布必须精确覆盖 4001 至 4100")
	}
}

// perLabVolumeStoreRow 核对单店 100 人、100 雇佣、500 段及当日 100 段。
func perLabVolumeStoreRow(t *testing.T, rows *sql.Rows, offset int) {
	t.Helper()
	var org, people, employments, segments, current int
	ensure(t, rows.Scan(&org, &people, &employments, &segments, &current))
	// 查询按组织号排序，偏移必须对应连续门店。
	if org != 4001+offset || people != 100 || employments != 100 || segments != 500 || current != 100 {
		t.Fatalf("门店分布错误：组织=%d 人=%d 雇佣=%d 段=%d 当日=%d", org, people, employments, segments, current)
	}
}

// perLabVolumeHTTP 使用原账号查回首店 100 人并展开首人详情。
func perLabVolumeHTTP(t *testing.T, a *approvalEnv, spec object) {
	t.Helper()
	q := object{"day": spec["arrivalDate"], "store": "4001", "size": 100}
	page := rosterQuery(t, a.reader, q)
	// 当日统计只计当前段，列表必须容纳首店全部人员。
	if sizeOf(page["items"]) != 100 || fmt.Sprint(page["people"], page["employments"], page["segments"]) != "100 100 100" {
		t.Fatal("首店真实 HTTP 未查回 100 人、100 雇佣和 100 个当日段")
	}
	row := perLabVolumeOriginalRow(t, page)
	q["snapshot"] = page["snapshot"]
	detail := a.reader.call(t, rosterPath+"detail", object{"query": q, "key": row["key"]}, 200)
	if sizeOf(detail["items"]) != 1 {
		t.Fatal("原首人的真实 HTTP 详情必须只含一个当前段")
	}
}

// perLabVolumeOriginalRow 在已返回页面内定位保留的原工号 0007。
func perLabVolumeOriginalRow(t *testing.T, page object) object {
	t.Helper()
	// 只在内存扫描当前页，不借助额外账号或额外查询。
	for _, item := range page["items"].([]any) {
		row, ok := item.(object)
		if ok && row["staffNo"] == "0007" {
			return row
		}
	}
	t.Fatal("首店列表未保留原首人 0007")
	return nil
}

// perLabVolumeOrgSQL 从真实首店复制 99 个有稳定编号的合成门店。
const perLabVolumeOrgSQL = `
-- 新门店沿用首店上级，编号和编码均不覆盖原记录。
INSERT INTO sys_org_units
	(id,tenant_id,parent_id,path,name,code,type,status,timezone)
SELECT 4001+n,o.tenant_id,o.parent_id,o.path||'/V'||n,
	'合成门店'||n,'V'||(4001+n),o.type,o.status,o.timezone
FROM generate_series(1,99) n
CROSS JOIN sys_org_units o
-- 原首店是本批组织目录的唯一复制源。
WHERE o.id=4001`

// perLabVolumeVersionSQL 为新门店生成当日有效的已核准组织版本。
const perLabVolumeVersionSQL = `
-- 审批号独立，生效日、地域和实际应用时刻沿用真实首店。
INSERT INTO hcm_org_version
	(tenant_id,org_id,parent_id,leader_id,merge_id,kind,brand,name,code,status,
	valid_from,valid_until,effective_at,approval_id,actor_id,evidence,applied_at)
SELECT v.tenant_id,4001+n,v.parent_id,v.leader_id,v.merge_id,v.kind,v.brand,
	'合成门店'||n,'V'||(4001+n),v.status,v.valid_from,v.valid_until,v.effective_at,
	'volume-org-'||n,v.actor_id,v.evidence,v.applied_at
FROM generate_series(1,99) n
-- 只复制原首店的核准组织事实。
CROSS JOIN hcm_org_version v WHERE v.org_id=4001`

// perLabVolumePositionSQL 为新门店建立独立编码的有效岗位。
const perLabVolumePositionSQL = `
-- 岗位引用按企业内唯一编码逐店生成。
INSERT INTO sys_positions (tenant_id,name,code,org_unit_id,status,type)
SELECT p.tenant_id,'合成店员'||n,'vpost'||(4001+n),4001+n,p.status,p.type
FROM generate_series(1,99) n
-- 原岗位提供有效状态和岗位类别。
CROSS JOIN sys_positions p WHERE p.org_unit_id=4001`

// perLabVolumePersonSQL 以原首人的企业和原修订生成其余 9999 人。
const perLabVolumePersonSQL = `
-- 永久人员号避开 P0007，所有人员均为 ACTIVE 合成档案。
INSERT INTO hcm_per_person
	(tenant_id,origin_book_id,revision_id,person_key,person_no,display_name,state,proof_ref)
SELECT p.tenant_id,p.origin_book_id,p.revision_id,'volume-person-'||n,
	'P'||(10000+n),'合成员工'||n,'ACTIVE','volume-person-proof-'||n
FROM generate_series(1,9999) n
-- 原首人提供同企业、同账套及已生效修订。
CROSS JOIN hcm_per_person p WHERE p.person_no='P0007'`

// perLabVolumeIdentifierSQL 为每人复制工号、核验号和外部号三类有效号码。
const perLabVolumeIdentifierSQL = `
-- 工号避开 0007，其余号码也按种类保持企业内唯一。
INSERT INTO hcm_per_identifier
	(tenant_id,valid_from,valid_until,origin_book_id,revision_id,person_id,
	kind,namespace,source_key,value_key,proof_ref,replaced_by)
SELECT p.tenant_id,i.valid_from,i.valid_until,p.origin_book_id,p.revision_id,p.id,
	i.kind,i.namespace,'volume-'||i.kind||'-'||n,
	CASE WHEN i.kind='STAFF' THEN (10000+n)::text ELSE 'V'||i.kind||'-'||n END,
	'volume-identifier-proof-'||n,i.replaced_by
FROM generate_series(1,9999) n
-- 用稳定人员键连接刚生成的人员，不依赖主键起点。
JOIN hcm_per_person p ON p.person_key='volume-person-'||n
CROSS JOIN hcm_per_identifier i
-- 三类号码的来源均为原首人真实入职结果。
WHERE i.person_id=(SELECT id FROM hcm_per_person WHERE person_no='P0007')`

// perLabVolumeEmploymentSQL 为其余人员各建一份覆盖五段的真实雇佣。
const perLabVolumeEmploymentSQL = `
-- 新雇佣从首段历史开始，原事件与修订均为真实有效引用。
INSERT INTO hcm_per_employment
	(tenant_id,valid_from,valid_until,origin_book_id,revision_id,employment_no,
	person_id,employer_key,relation_kind,relation_proof,exit_ref,last_event_id)
SELECT p.tenant_id,$1::date-400,NULL,p.origin_book_id,p.revision_id,
	'VE'||(10000+n),p.id,o.employer_key,o.relation_kind,
	'volume-employment-proof-'||n,NULL,o.last_event_id
FROM generate_series(1,9999) n
-- 每人仅生成一份雇佣，并沿用原首人的公司关系。
JOIN hcm_per_person p ON p.person_key='volume-person-'||n
CROSS JOIN hcm_per_employment o
WHERE o.person_id=(SELECT id FROM hcm_per_person WHERE person_no='P0007')`

// perLabVolumeOriginalSQL 前移原雇佣首日，使新增历史段完整覆盖且不重叠。
const perLabVolumeOriginalSQL = `
-- 只调整有效期，保留首人的号码、原修订和生效事件。
UPDATE hcm_per_employment SET valid_from=$1::date-400,version=version+1
WHERE person_id=(SELECT id FROM hcm_per_person WHERE person_no='P0007')`

// perLabVolumeHistorySQL 为首人补四段连续历史，原当日段保持不变。
const perLabVolumeHistorySQL = `
-- 四段各占 100 日，终点恰为下一段起点。
INSERT INTO hcm_per_segment
	(tenant_id,valid_from,valid_until,origin_book_id,revision_id,segment_no,
	employment_id,kind,parent_id,org_id,worksite_key,site_zone,position_key,
	share_key,fte,quota_key,occupancy_key,pay_group,payor_key,currency,proof_ref,replaced_by)
SELECT s.tenant_id,$1::date-(5-j)*100,$1::date-(4-j)*100,s.origin_book_id,s.revision_id,
	'V0007-'||j,s.employment_id,'PRIMARY',NULL,s.org_id,s.worksite_key,s.site_zone,s.position_key,
	'vshare-0007-'||j,s.fte,'vquota-0007-'||j,'vocc-0007-'||j,
	s.pay_group,s.payor_key,s.currency,'volume-segment-proof-0007-'||j,NULL
FROM generate_series(1,4) j
-- 复制真实首段时排除新段，原段当日仍然可见。
CROSS JOIN hcm_per_segment s
WHERE s.employment_id=(SELECT e.id FROM hcm_per_employment e
	JOIN hcm_per_person p ON p.id=e.person_id WHERE p.person_no='P0007')`

// perLabVolumeSegmentSQL 为其余雇佣各生成四段历史和一段当日主职。
const perLabVolumeSegmentSQL = `
-- 每人五段首尾相接，前 99 名补入首店，其余每 100 名依次分配一店。
INSERT INTO hcm_per_segment
	(tenant_id,valid_from,valid_until,origin_book_id,revision_id,segment_no,
	employment_id,kind,parent_id,org_id,worksite_key,site_zone,position_key,
	share_key,fte,quota_key,occupancy_key,pay_group,payor_key,currency,proof_ref,replaced_by)
SELECT e.tenant_id,$1::date-(5-j)*100,
	CASE WHEN j<5 THEN $1::date-(4-j)*100 ELSE NULL END,
	e.origin_book_id,e.revision_id,'VS'||(10000+n)||'-'||j,e.id,'PRIMARY',NULL,
	4001+n/100,'V'||(4001+n/100),o.site_zone,
	CASE WHEN n/100=0 THEN 'post1' ELSE 'vpost'||(4001+n/100) END,
	'vshare-'||n||'-'||j,o.fte,'vquota-'||n||'-'||j,'vocc-'||n||'-'||j,
	o.pay_group,o.payor_key,o.currency,'volume-segment-proof-'||n||'-'||j,NULL
FROM generate_series(1,9999) n
-- 五段生成只依赖已装配的雇佣和原首段。
CROSS JOIN generate_series(1,5) j
JOIN hcm_per_person p ON p.person_key='volume-person-'||n
JOIN hcm_per_employment e ON e.person_id=p.id
CROSS JOIN hcm_per_segment o
-- 原真实段提供地域、份额、发薪主体和币种。
WHERE o.segment_no=(SELECT segment_no FROM hcm_per_segment s
	JOIN hcm_per_employment e0 ON e0.id=s.employment_id
	JOIN hcm_per_person p0 ON p0.id=e0.person_id
	WHERE p0.person_no='P0007' AND s.valid_from=$1::date)`

// perLabVolumeTermSQL 为其余雇佣各生成到岗日生效的任职状态。
const perLabVolumeTermSQL = `
-- 新状态沿用原 PROBATION 值及真实核准证明。
INSERT INTO hcm_per_term
	(tenant_id,valid_from,valid_until,origin_book_id,revision_id,
	employment_id,axis,value_key,proof_ref,replaced_by)
SELECT e.tenant_id,$1::date,NULL,e.origin_book_id,e.revision_id,
	e.id,o.axis,o.value_key,'volume-term-proof-'||n,NULL
FROM generate_series(1,9999) n
-- 每个新雇佣仅添加一条当日状态。
JOIN hcm_per_person p ON p.person_key='volume-person-'||n
JOIN hcm_per_employment e ON e.person_id=p.id
CROSS JOIN hcm_per_term o
WHERE o.axis='STATUS' AND o.employment_id=(SELECT e0.id FROM hcm_per_employment e0
	JOIN hcm_per_person p0 ON p0.id=e0.person_id WHERE p0.person_no='P0007')`

// perLabVolumeCounterSQL 推进永久号序列，避免后续真实发号撞上合成人员。
const perLabVolumeCounterSQL = `
-- 序列只能前进，同时保留原编号规则引用。
UPDATE hcm_per_counter SET next_value=20000,version=version+1
WHERE series_key='permanent'`

// perLabVolumeDistributionSQL 以单条聚合 SQL 返回全部门店及当日分布。
const perLabVolumeDistributionSQL = `
-- 只统计目标百店，关联不依赖登录账号。
SELECT s.org_id,COUNT(DISTINCT p.id),COUNT(DISTINCT e.id),COUNT(s.id),
	COUNT(s.id) FILTER (WHERE s.valid_from<=$1::date
		AND (s.valid_until IS NULL OR s.valid_until>$1::date))
FROM hcm_per_segment s
JOIN hcm_per_employment e ON e.tenant_id=s.tenant_id AND e.id=s.employment_id
-- 人员关联同时限定企业，防止跨企业编号误配。
JOIN hcm_per_person p ON p.tenant_id=e.tenant_id AND p.id=e.person_id
WHERE s.org_id BETWEEN 4001 AND 4100
-- 固定排序便于逐店精确核对。
GROUP BY s.org_id ORDER BY s.org_id`
