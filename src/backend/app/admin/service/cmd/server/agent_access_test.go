// AI 接入的启动装配：开关默认关。库里没有令牌表时只关掉这一项，日志是固定的一行。
package main

import (
	"bytes"
	"database/sql"
	"log"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/agenttoken"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// agentStart 用指定的开关值装配一次，返回结果和日志。
func agentStart(t *testing.T, db *sql.DB, value string) (agenttoken.Setup, string) {
	t.Helper()
	out, before := &bytes.Buffer{}, log.Writer()
	log.SetOutput(out)
	defer log.SetOutput(before)
	got := agentAccess(t.Context(), db, func(name string) string { return map[string]string{"PLAT_AGENT_ACCESS": value}[name] })
	return got, out.String()
}

// TestAgentAccessCheckFailed 连不上库时同样只关掉这一项，日志不带原因。
func TestAgentAccessCheckFailed(t *testing.T) {
	conn, err := sql.Open("postgres", "postgres://synthetic-user:synthetic-secret@127.0.0.1:1/synthetic-lib?sslmode=disable")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	got, text := agentStart(t, conn, "1")
	require.Equal(t, agenttoken.Setup{Open: true}, got)
	require.Regexp(t, regexp.MustCompile(`^\S+ \S+ PLAT_AGENT_ACCESS_OFF reason=CHECK\n$`), text)
}

// openStage 用部署库的登记打开临时库。
func openStage(t *testing.T, s startSite) *localdb.Database {
	t.Helper()
	for _, name := range []string{"PLAT_DSN", "PLAT_DB_TARGET", "PLAT_DB_MARK"} {
		t.Setenv(name, s.env[name])
	}
	db, err := localdb.Open(t.Context(), s.env["PLAT_DSN"])
	require.NoError(t, err)
	t.Cleanup(db.Close)
	return db
}

// TestDatabaseAgentAccess 0010 没有令牌表：打开开关时写固定的一行，不打开时不写。补上表以后只有填 1 才开。
func TestDatabaseAgentAccess(t *testing.T) {
	s := stageDatabase(t)
	stageTables(t, s)
	db := openStage(t, s)
	got, text := agentStart(t, db.MaintenanceSQL(), "1")
	require.Equal(t, agenttoken.Setup{Open: true}, got)
	require.Regexp(t, regexp.MustCompile(`^\S+ \S+ PLAT_AGENT_ACCESS_OFF reason=SCHEMA\n$`), text)
	got, text = agentStart(t, db.MaintenanceSQL(), "")
	require.Equal(t, []any{agenttoken.Setup{}, ""}, []any{got, text})
	// 只要表在就算装好，结构对不对由安装流程核对。
	raw, err := sql.Open("postgres", s.env["PLAT_DSN"])
	require.NoError(t, err)
	defer func() { require.NoError(t, raw.Close()) }()
	stageExec(t, raw, "CREATE TABLE hcm_agent_token(id bigint)")
	for value, open := range map[string]bool{"1": true, "": false, "0": false, "true": false} {
		got, text = agentStart(t, db.MaintenanceSQL(), value)
		require.Equal(t, []any{agenttoken.Setup{Installed: true, Open: open}, ""}, []any{got, text}, value)
	}
}
