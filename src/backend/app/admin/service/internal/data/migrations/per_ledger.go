// 升级盘点仅返回每家企业的计数、水位和摘要，不返回任何人员原文。
package migrations

import (
	"context"
	"database/sql"
	"errors"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"maps"
	"slices"
)

// PERTenantInventory 是同一只读快照内企业的可复核账面。
type PERTenantInventory struct {
	Tenant      int64  // 企业编号
	Fingerprint string // 所处结构版本
	People      int64  // 自然人行数
	Watermark   int64  // 人员主键最高水位
	NextNumber  int64  // 永久号序列下一可签发号码
	Leases      int64  // 包含到期未核的全部遗留租约
	Digest      string // 企业账簿及人事事实的稳定摘要
}

// perLedgerBase 对每行在库内取摘要，排序后聚合。固定 UTC 避免会话时区改变同一事实的表示。
const perLedgerBase = `WITH ledger AS (
SELECT tenant_id, 'hcm_book' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_book r
UNION ALL
SELECT tenant_id, 'hcm_case' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_case r
UNION ALL
SELECT tenant_id, 'hcm_revision' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_revision r
UNION ALL
SELECT tenant_id, 'hcm_execution' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_execution r
UNION ALL
SELECT tenant_id, 'hcm_command' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_command r
UNION ALL
SELECT tenant_id, 'hcm_per_access_link' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_per_access_link r
UNION ALL
-- 按企业合并其余受控事实，不拼接外部表名。
SELECT tenant_id, 'hcm_per_artifact' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_per_artifact r
UNION ALL
-- 仅折算 basis 完整的兼容默认值。
SELECT tenant_id, 'hcm_per_basis' AS source, sha256(convert_to((CASE
 WHEN to_jsonb(r) @> '{"proof_schema":"LEGACY"}'::jsonb
 THEN to_jsonb(r)-ARRAY['proof_schema'] ELSE to_jsonb(r) END)::text,'UTF8')) AS value FROM hcm_per_basis r
UNION ALL
SELECT tenant_id, 'hcm_per_batch' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_per_batch r
UNION ALL
SELECT tenant_id, 'hcm_per_change' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_per_change r
UNION ALL
SELECT tenant_id, 'hcm_per_claim' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_per_claim r
UNION ALL
SELECT tenant_id, 'hcm_per_counter' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_per_counter r
UNION ALL
-- 按企业合并其余受控事实，不拼接外部表名。
SELECT tenant_id, 'hcm_per_effect' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_per_effect r
UNION ALL
-- 仅折算 employment 完整的兼容默认值。
SELECT tenant_id, 'hcm_per_employment' AS source, sha256(convert_to((CASE
 WHEN to_jsonb(r) @> '{"hired_on":null,"episode_key":null}'::jsonb THEN to_jsonb(r)-ARRAY['hired_on','episode_key']
 WHEN to_jsonb(r) @> '{"episode_key":null}'::jsonb THEN to_jsonb(r)-'episode_key'
 WHEN to_jsonb(r) @> '{"hired_on":null}'::jsonb AND NOT (to_jsonb(r) ? 'episode_key')
 THEN to_jsonb(r)-ARRAY['hired_on'] ELSE to_jsonb(r) END)::text,'UTF8')) AS value FROM hcm_per_employment r
UNION ALL
SELECT tenant_id, 'hcm_per_group' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_per_group r
UNION ALL
-- 仅当三个列同时为完整兼容值时才折算。
SELECT tenant_id, 'hcm_per_handoff' AS source, sha256(convert_to((CASE
 WHEN to_jsonb(r) @> '{"format_code":"LEGACY","followup_id":null,"paid_basis_id":null}'::jsonb
 THEN to_jsonb(r)-ARRAY['format_code','followup_id','paid_basis_id'] ELSE to_jsonb(r) END)::text,'UTF8')) AS value FROM hcm_per_handoff r
UNION ALL
SELECT tenant_id, 'hcm_per_identifier' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_per_identifier r
UNION ALL
SELECT tenant_id, 'hcm_per_item' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_per_item r
UNION ALL
-- 按企业合并其余受控事实，不拼接外部表名。
SELECT tenant_id, 'hcm_per_person' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_per_person r
UNION ALL
-- 仅折算 policy 完整的兼容默认值。
SELECT tenant_id, 'hcm_per_policy' AS source, sha256(convert_to((CASE
 WHEN to_jsonb(r) @> '{"version":1,"state":"LEGACY","closed_by":null,"maker_binding_id":null,"checker_binding_id":null,"decision_at":null,"voided_at":null}'::jsonb
 THEN to_jsonb(r)-ARRAY['version','state','closed_by','maker_binding_id','checker_binding_id','decision_at','voided_at'] ELSE to_jsonb(r) END)::text,'UTF8')) AS value FROM hcm_per_policy r
UNION ALL
SELECT tenant_id, 'hcm_per_resolution' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_per_resolution r
UNION ALL
-- 仅折算 seat 完整的兼容默认值。
SELECT tenant_id, 'hcm_per_seat' AS source, sha256(convert_to((CASE
 WHEN to_jsonb(r) @> '{"slice_no":1,"superseded_by":null}'::jsonb
 THEN to_jsonb(r)-ARRAY['slice_no','superseded_by'] ELSE to_jsonb(r) END)::text,'UTF8')) AS value FROM hcm_per_seat r
UNION ALL
-- 仅折算 segment 完整的兼容默认值。
SELECT tenant_id, 'hcm_per_segment' AS source, sha256(convert_to((CASE
 WHEN to_jsonb(r) @> '{"department_id":null,"supervisor_id":null,"seat_exempt":false,"exempt_ref":null}'::jsonb
 THEN to_jsonb(r)-ARRAY['department_id','supervisor_id','seat_exempt','exempt_ref'] ELSE to_jsonb(r) END)::text,'UTF8')) AS value FROM hcm_per_segment r
UNION ALL
SELECT tenant_id, 'hcm_per_slice' AS source, sha256(convert_to(to_jsonb(r)::text,'UTF8')) AS value FROM hcm_per_slice r
UNION ALL
-- 按企业合并其余受控事实，不拼接外部表名。
-- 仅折算 term 完整的兼容默认值。
SELECT tenant_id, 'hcm_per_term' AS source, sha256(convert_to((CASE
 WHEN to_jsonb(r) @> '{"planned_until":null}'::jsonb
 THEN to_jsonb(r)-ARRAY['planned_until'] ELSE to_jsonb(r) END)::text,'UTF8')) AS value FROM hcm_per_term r
UNION ALL
-- 比对组织、审批、角色授权及账号配置，敏感行仅在库内参与摘要。
SELECT tenant_id,'directory_changes',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM directory_changes r
UNION ALL
SELECT tenant_id,'files',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM files r
UNION ALL
SELECT tenant_id,'hcm_assignment',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_assignment r
UNION ALL
SELECT tenant_id,'hcm_book_org',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_book_org r
UNION ALL
SELECT tenant_id,'hcm_delegation',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_delegation r
UNION ALL
SELECT tenant_id,'hcm_direct_grant',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_direct_grant r
UNION ALL
-- 比对组织、审批、角色授权及账号配置，敏感行仅在库内参与摘要。
SELECT tenant_id,'hcm_event',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_event r
UNION ALL
SELECT tenant_id,'hcm_file_ref',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_file_ref r
UNION ALL
SELECT tenant_id,'hcm_flow_rule',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_flow_rule r
UNION ALL
SELECT tenant_id,'hcm_grant',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_grant r
UNION ALL
SELECT tenant_id,'hcm_member_scope',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_member_scope r
UNION ALL
SELECT tenant_id,'hcm_org_version',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_org_version r
UNION ALL
-- 比对组织、审批、角色授权及账号配置，敏感行仅在库内参与摘要。
SELECT tenant_id,'hcm_provision',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_provision r
UNION ALL
SELECT tenant_id,'hcm_role_profile',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_role_profile r
UNION ALL
-- 仅兼容默认值等同旧列缺省，已有值仍按原样核验。
SELECT tenant_id,'hcm_task',sha256(convert_to((CASE WHEN to_jsonb(r)->'pool_mode'='false'::jsonb THEN to_jsonb(r)-'pool_mode' ELSE to_jsonb(r) END)::text,'UTF8')) FROM hcm_task r
UNION ALL
SELECT tenant_id,'hcm_tenant_guard',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_tenant_guard r
UNION ALL
SELECT tenant_id,'sys_memberships',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM sys_memberships r
UNION ALL
SELECT tenant_id,'sys_membership_org_units',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM sys_membership_org_units r
UNION ALL
-- 比对组织、审批、角色授权及账号配置，敏感行仅在库内参与摘要。
SELECT tenant_id,'sys_membership_positions',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM sys_membership_positions r
UNION ALL
SELECT tenant_id,'sys_membership_roles',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM sys_membership_roles r
UNION ALL
SELECT tenant_id,'sys_org_units',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM sys_org_units r
UNION ALL
SELECT tenant_id,'sys_positions',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM sys_positions r
UNION ALL
SELECT tenant_id,'sys_roles',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM sys_roles r
UNION ALL
SELECT tenant_id,'sys_role_permissions',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM sys_role_permissions r
UNION ALL
-- 比对组织、审批、角色授权及账号配置，敏感行仅在库内参与摘要。
SELECT tenant_id,'sys_users',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM sys_users r
UNION ALL
-- 仅兼容默认值等同旧列缺省，已有值仍按原样核验。
SELECT tenant_id,'sys_user_credentials',sha256(convert_to((CASE WHEN to_jsonb(r)->'issue_no'='null'::jsonb AND to_jsonb(r)->'issue_epoch'='null'::jsonb THEN to_jsonb(r)-'issue_no'-'issue_epoch' ELSE to_jsonb(r) END)::text,'UTF8')) FROM sys_user_credentials r
UNION ALL
SELECT id,'sys_tenants',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM sys_tenants r
UNION ALL
SELECT u.tenant_id,'hcm_person_binding',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_person_binding r LEFT JOIN sys_users u ON u.id=r.user_id
UNION ALL
-- 仅兼容默认值等同旧列缺省，已有值仍按原样核验。
SELECT u.tenant_id,'hcm_account_epoch',sha256(convert_to((CASE WHEN to_jsonb(r)->'stop_sources'='[]'::jsonb THEN to_jsonb(r)-'stop_sources' ELSE to_jsonb(r) END)::text,'UTF8')) FROM hcm_account_epoch r LEFT JOIN sys_users u ON u.id=r.user_id
`

// perLedgerCases 是兼容扩展中的新增事实，旧结构不读取这些表。
const perLedgerCases = `
UNION ALL
SELECT tenant_id,'hcm_per_registration',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_registration r
UNION ALL
SELECT tenant_id,'hcm_per_entry_access',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_entry_access r
UNION ALL
SELECT tenant_id,'hcm_per_activation',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_activation r
UNION ALL
SELECT tenant_id,'hcm_per_docket',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_docket r
UNION ALL
SELECT tenant_id,'hcm_per_involvement',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_involvement r
-- 排他、核查与逐次处置依据也须逐企业比较。
UNION ALL
SELECT tenant_id,'hcm_per_exclusion',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_exclusion r
UNION ALL
SELECT tenant_id,'hcm_per_review',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_review r
UNION ALL
SELECT tenant_id,'hcm_per_task_pool',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_task_pool r
UNION ALL
SELECT tenant_id,'hcm_per_evidence',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_evidence r
`

// perLedgerMaterials 仅比较各企业资料事实的单向摘要，不外传密文或引用。
const perLedgerMaterials = `
UNION ALL
SELECT tenant_id,'hcm_per_profile',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_profile r
UNION ALL
SELECT tenant_id,'hcm_per_secret',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_secret r
UNION ALL
SELECT tenant_id,'hcm_per_asset',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_asset r
UNION ALL
SELECT tenant_id,'hcm_per_recognition',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_recognition r
-- 逐项保留来源，跨表相同摘要不可相互抵消。
UNION ALL
SELECT tenant_id,'hcm_per_view_log',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_view_log r
UNION ALL
SELECT tenant_id,'hcm_per_stewardship',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_stewardship r
UNION ALL
SELECT tenant_id,'hcm_per_field_policy',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_field_policy r
UNION ALL
SELECT tenant_id,'hcm_per_retention',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_retention r
-- 逐项保留来源，跨表相同摘要不可相互抵消。
UNION ALL
SELECT tenant_id,'hcm_per_upload',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_upload r
UNION ALL
SELECT tenant_id,'hcm_per_part',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_part r
UNION ALL
SELECT tenant_id,'hcm_per_import_line',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_import_line r
UNION ALL
SELECT tenant_id,'hcm_per_hold',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_hold r
-- 逐项保留来源，跨表相同摘要不可相互抵消。
UNION ALL
SELECT tenant_id,'hcm_per_note',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_note r
UNION ALL
SELECT tenant_id,'hcm_per_archive_map',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_archive_map r
`

// perLedgerPeriods 兼容切换期间仍须按企业计入号主和期间依据。
const perLedgerPeriods = `
UNION ALL
SELECT tenant_id,'hcm_per_series',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_series r
UNION ALL
SELECT tenant_id,'hcm_per_staff_owner',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_staff_owner r
UNION ALL
SELECT tenant_id,'hcm_per_number_hold',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_number_hold r
UNION ALL
SELECT tenant_id,'hcm_per_capacity',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_capacity r
UNION ALL
SELECT tenant_id,'hcm_per_pay',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_pay r
-- 闭锁、工号用途与岗位和签发版本分别计入。
UNION ALL
SELECT tenant_id,'hcm_per_period_lock',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_period_lock r
UNION ALL
SELECT tenant_id,'hcm_per_staff_use',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_staff_use r
UNION ALL
SELECT tenant_id,'hcm_per_post_version',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_post_version r
UNION ALL
SELECT tenant_id,'hcm_per_slice_proof',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_slice_proof r
`

// perLedgerActions 交接与报到事实按企业单独计入，包含尝试、代次和原授权来源。
const perLedgerActions = `
UNION ALL
SELECT tenant_id,'hcm_per_arrival',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_arrival r
UNION ALL
SELECT tenant_id,'hcm_per_arrival_check',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_arrival_check r
UNION ALL
SELECT tenant_id,'hcm_per_decision',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_decision r
UNION ALL
SELECT tenant_id,'hcm_per_exit_current',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_exit_current r
-- 执行与承接可在不同阶段形成，按实际记录核对。
UNION ALL
SELECT tenant_id,'hcm_per_instruction',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_instruction r
UNION ALL
SELECT tenant_id,'hcm_per_grant_basis',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_grant_basis r
UNION ALL
SELECT tenant_id,'hcm_per_followup',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_followup r
UNION ALL
SELECT tenant_id,'hcm_per_delivery',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_per_delivery r
`

// perLedgerTokens 个人令牌按企业计入，摘要只在库内参与计算。
const perLedgerTokens = `
UNION ALL
SELECT tenant_id,'hcm_agent_token',sha256(convert_to(to_jsonb(r)::text,'UTF8')) FROM hcm_agent_token r
`

// perBatchLeases 每个非空租约各算一笔，过期但尚未核清的任务也不能遗漏。
const perBatchLeases = `), leases AS (
 SELECT tenant_id FROM hcm_per_batch WHERE lease_until IS NOT NULL`

// perRecognitionLeases 资料扩展已有识别任务，早于交接表上线。
const perRecognitionLeases = `
 UNION ALL SELECT tenant_id FROM hcm_per_recognition WHERE lease_until IS NOT NULL`

// perDeliveryLeases 逐日交接扩展后再核对投递租约。
const perDeliveryLeases = `
 UNION ALL SELECT tenant_id FROM hcm_per_delivery WHERE lease_until IS NOT NULL`

// perLedgerTotals 对新旧目录使用同一比较口径。
const perLedgerTotals = `
-- 固定来源与行摘要顺序，不依赖物理存储顺序。
), totals AS (
 SELECT tenant_id,encode(sha256(convert_to(string_agg(source||encode(value,'hex'),'' ORDER BY source COLLATE "C",value),'UTF8')),'hex') AS digest
 FROM ledger GROUP BY tenant_id
), people AS (
 SELECT tenant_id,count(*) AS total,max(id) AS highest FROM hcm_per_person GROUP BY tenant_id
), jobs AS (
 SELECT tenant_id,count(*) AS active FROM leases GROUP BY tenant_id
), numbers AS (
 SELECT tenant_id,next_value FROM hcm_per_counter WHERE series_key='permanent'
-- 永久编号水位与人员记录主键分别核验。
), tenants AS (
 SELECT id AS tenant_id FROM sys_tenants UNION SELECT tenant_id FROM totals WHERE tenant_id IS NOT NULL
)
SELECT tenant_id,coalesce(total,0),coalesce(highest,0),coalesce(active,0),coalesce(next_value,0),
 encode(sha256(convert_to(coalesce(digest,'')||':'||coalesce((SELECT digest FROM totals WHERE tenant_id IS NULL),''),'UTF8')),'hex')
FROM tenants LEFT JOIN totals USING(tenant_id) LEFT JOIN people USING(tenant_id) LEFT JOIN jobs USING(tenant_id) LEFT JOIN numbers USING(tenant_id)
ORDER BY tenant_id`

// readPERTenants 与目录盘点共用只读事务，不按企业逐个查库。
func readPERTenants(ctx context.Context, tx *sql.Tx, fp string) ([]PERTenantInventory, error) {
	if _, err := tx.ExecContext(ctx, "SET LOCAL TIME ZONE 'UTC'"); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, perLedgerQuery(fp))
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(rows.Close)
	return scanPERTenants(rows, fp)
}

// perLedgerQuery 按冻结目录选择已存在的表，旧版不尝试读取新增表。
func perLedgerQuery(fp string) string {
	rows, leases := perLedgerBase+perLedgerCases, perBatchLeases
	// 各代保护库的表都与末版兼容库相同，登记新版时不用再改这里。
	if fp == per0007TrustedFingerprint || guardSource(fp) {
		rows += perLedgerMaterials + perLedgerPeriods + perLedgerActions
		leases += perRecognitionLeases + perDeliveryLeases
	}
	switch fp {
	// 令牌表只在这一版以后才有。
	case perAgentTokenFingerprint:
		rows += perLedgerTokens
	// 期间和资料两版都有识别任务，均尚无投递表。
	case per0006TrustedFingerprint:
		rows += perLedgerMaterials + perLedgerPeriods
		leases += perRecognitionLeases
	case per0005TrustedFingerprint:
		rows += perLedgerMaterials
		leases += perRecognitionLeases
	case per0010TrustedFingerprint:
		rows = perLedgerBase
	}
	return rows + leases + perLedgerTotals
}

// scanPERTenants 逐行核实租户和摘要。
func scanPERTenants(rows *sql.Rows, fp string) ([]PERTenantInventory, error) {
	var result []PERTenantInventory
	// 企业标识不明时不得返回残缺或伪造的空盘点。
	for rows.Next() {
		row := PERTenantInventory{Fingerprint: fp}
		if err := rows.Scan(&row.Tenant, &row.People, &row.Watermark, &row.Leases, &row.NextNumber, &row.Digest); err != nil || row.Tenant <= 0 {
			return nil, errors.New("无法核定企业账面")
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

// PERDrift 按企业编号列出缺失、新增、重复或内容不同的企业。
func PERDrift(before, after PERInventory) []int64 {
	seen := make(map[int64]PERTenantInventory)
	bad := make(map[int64]bool)
	for _, row := range before.Tenants {
		if _, ok := seen[row.Tenant]; ok {
			bad[row.Tenant] = true
		}
		seen[row.Tenant] = row
	}
	// 读过即移除，第二次出现的企业也必须计入差异。
	for _, row := range after.Tenants {
		if want, ok := seen[row.Tenant]; !ok || row != want {
			bad[row.Tenant] = true
		}
		delete(seen, row.Tenant)
	}
	return perChangedIDs(bad, seen)
}

// perChangedIDs 补齐目标副本中缺失的企业，按编号稳定排序。
func perChangedIDs(bad map[int64]bool, seen map[int64]PERTenantInventory) []int64 {
	for id := range seen {
		bad[id] = true
	}
	return slices.Sorted(maps.Keys(bad))
}

// CapturePER 在同一只读快照取得目录和分企业账面，部分目录只允许诊断。
func CapturePER(ctx context.Context, db *sql.DB) (PERInventory, error) {
	if db == nil {
		return PERInventory{}, errors.New("缺少盘点连接")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return PERInventory{}, err
	}
	defer cleanup.Finish(tx.Rollback)
	inv, err := inspectPER(ctx, tx)
	// 部分结构不能访问未核准的业务表。
	if err == nil && (inv.Stage == "0010" || inv.Stage == "0011") {
		inv.Tenants, err = readPERTenants(ctx, tx, inv.Fingerprint)
	}
	if err != nil {
		return PERInventory{}, err
	}
	return inv, tx.Commit()
}
