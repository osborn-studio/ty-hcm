// 开户兼容扩展：旧凭据保持原语义，账号停止来源及发行代次使用兼容默认值。
package migrations

import (
	"database/sql"
	"testing"
)

// per0004AccountColumnQuery 逐列核对发行序号、发行代次和停止来源的物理定义。
const per0004AccountColumnQuery = `SELECT
 count(*) FILTER (WHERE table_name=$1 AND column_name=$2 AND data_type='bigint'
  AND is_nullable='YES' AND column_default IS NULL),
 count(*) FILTER (WHERE table_name=$1 AND column_name=$3 AND data_type='bigint'
  AND is_nullable='YES' AND column_default IS NULL),
 count(*) FILTER (WHERE table_name=$4 AND column_name=$5 AND data_type='jsonb'
  AND is_nullable='NO' AND column_default=$6)
 FROM information_schema.columns
 WHERE table_schema=current_schema() AND
 ((table_name=$1 AND column_name IN ($2,$3)) OR (table_name=$4 AND column_name=$5))`

// per0004CredentialState 保存旧凭据回读值及兼容发行列。
type per0004CredentialState struct {
	identifier     string        // 原登录标识
	credential     string        // 原凭据内容
	identityType   string        // 原身份类型
	credentialType string        // 原凭据类型
	primary        bool          // 原主凭据默认标记
	status         string        // 原凭据默认状态
	issueNo        sql.NullInt64 // 可空发行序号
	issueEpoch     sql.NullInt64 // 可空发行代次
}

// TestPER0004LegacyCredentialAndStopSourceCompatibility 旧凭据可原样读取，新列不强迫旧数据补值。
func TestPER0004LegacyCredentialAndStopSourceCompatibility(t *testing.T) {
	db := orgDB(t)
	requirePER0004AccountColumns(t, db)
	insertPER0004LegacyCredential(t, db)
	requirePER0004LegacyCredential(t, readPER0004LegacyCredential(t, db))
	requirePER0004StopSourceDefaults(t, db)
}

// requirePER0004AccountColumns 要求两个发行列为可空 bigint，停止来源为非空 jsonb 空数组。
func requirePER0004AccountColumns(t *testing.T, db *sql.DB) {
	t.Helper()
	var issueNo, issueEpoch, stopSources int
	err := db.QueryRowContext(t.Context(), per0004AccountColumnQuery,
		"sys_user_credentials", "issue_no", "issue_epoch", "hcm_account_epoch", "stop_sources", "'[]'::jsonb").
		Scan(&issueNo, &issueEpoch, &stopSources)
	checkOK(t, err)
	if issueNo != 1 || issueEpoch != 1 || stopSources != 1 {
		t.Fatal("账号发行或停止来源列的类型、空值及默认值不符合兼容契约")
	}
}

// insertPER0004LegacyCredential 只提供旧凭据必填值，以验证原有数据库默认值。
func insertPER0004LegacyCredential(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `INSERT INTO sys_user_credentials
 (tenant_id,user_id,identifier,credential) VALUES ($1,$2,$3,$4)`,
		1, 1001, "legacy-user", "synthetic-legacy-hash")
	checkOK(t, err)
}

// readPER0004LegacyCredential 回读合成旧凭据和新增发行列。
func readPER0004LegacyCredential(t *testing.T, db *sql.DB) per0004CredentialState {
	t.Helper()
	var got per0004CredentialState
	err := db.QueryRowContext(t.Context(), `SELECT identifier,credential,identity_type,credential_type,
 is_primary,status,issue_no,issue_epoch FROM sys_user_credentials WHERE tenant_id=$1 AND user_id=$2`, 1, 1001).
		Scan(&got.identifier, &got.credential, &got.identityType, &got.credentialType,
			&got.primary, &got.status, &got.issueNo, &got.issueEpoch)
	checkOK(t, err)
	return got
}

// requirePER0004LegacyCredential 保留用户名口令、原值、非主凭据及启用默认值。
func requirePER0004LegacyCredential(t *testing.T, got per0004CredentialState) {
	t.Helper()
	if got.identifier != "legacy-user" || got.credential != "synthetic-legacy-hash" ||
		got.identityType != "USERNAME" || got.credentialType != "PASSWORD_HASH" {
		t.Fatal("旧用户名口令凭据的原值或类型默认值发生变化")
	}
	// 历史未显式指定的记录仍为非主凭据和启用状态。
	if got.primary || got.status != "ENABLED" {
		t.Fatal("旧凭据主标记或状态默认值发生变化")
	}
	if got.issueNo.Valid || got.issueEpoch.Valid {
		t.Fatal("旧凭据不应被回填发行序号或发行代次")
	}
}

// requirePER0004StopSourceDefaults 原账号代次从一起始、未失效，停止来源默认为空数组。
func requirePER0004StopSourceDefaults(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), "INSERT INTO hcm_account_epoch(user_id) VALUES ($1)", 1001)
	checkOK(t, err)
	var version int64
	var invalidatedAt sql.NullTime
	var sources []byte
	err = db.QueryRowContext(t.Context(), `SELECT version,invalidated_at,stop_sources
 FROM hcm_account_epoch WHERE user_id=$1`, 1001).Scan(&version, &invalidatedAt, &sources)
	checkOK(t, err)
	if version != 1 || invalidatedAt.Valid || string(sources) != "[]" {
		t.Fatal("旧账号代次、失效时刻或停止来源默认值不兼容")
	}
}
