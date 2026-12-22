// 仅在 testdata 目录由人工显式运行，服务和自动化测试均不调用此命令。
package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"

	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/uxisolation"
	"golang.org/x/crypto/bcrypt"
)

// main 只接受新建本机副本，禁止输出连接串与凭据。
func main() {
	if err := run(context.Background(), os.Getenv("UX_PURPOSE"), os.Getenv("UX_DSN")); err != nil {
		log.Fatal("目标不符、已存在数据或初始化失败，已拒绝继续")
	}
}

// run 验证地址、数据目录和账号后才允许准备空库。
func run(ctx context.Context, purpose, raw string) error {
	if purpose != "demo" && purpose != "restore" {
		return errors.New("用途错误")
	}
	if err := uxisolation.ValidateTarget(raw, purpose); err != nil {
		return err
	}
	db, err := sql.Open("postgres", raw)
	if err != nil {
		return err
	}
	defer db.Close()
	if err = empty(ctx, db, purpose); err != nil || purpose == "restore" {
		return err
	}
	local, err := localdb.Open(ctx, raw)
	if err != nil {
		return err
	}
	defer local.Close()
	if err = local.Prepare(ctx); err != nil {
		return err
	}
	return populate(ctx, db)
}

// empty 恢复检查只读，核对服务端真实目录及目标实例。
func empty(ctx context.Context, db *sql.DB, purpose string) error {
	port := "55489"
	if purpose == "restore" {
		port = "55490"
	}
	expected := filepath.Join(os.Getenv("LOCALAPPDATA"), "ty-hcm", "ux-418422", "pg"+port)
	var folder string
	var clean bool
	err := db.QueryRowContext(ctx, `SELECT current_setting('data_directory'),
  current_user='uxlab' AND current_database()='plat_dev' AND inet_server_port()::text=$1
  AND NOT EXISTS(SELECT FROM pg_stat_user_tables)`, port).Scan(&folder, &clean)
	if err != nil || !clean || !strings.EqualFold(filepath.Clean(folder), expected) {
		return errors.New("非空或非演示实例")
	}
	return nil
}

// populate 样本与本机密码一同提交，失败时不留部分身份。
func populate(ctx context.Context, db *sql.DB) error {
	seed, err := os.ReadFile("demo.sql")
	if err != nil {
		return err
	}
	secret := os.Getenv("UX_SAMPLE_PASSWORD")
	if len(secret) < 20 {
		return errors.New("缺少独立演示凭据")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(secret), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, string(seed)); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO sys_user_credentials(tenant_id,user_id,identity_type,identifier,credential_type,credential,is_primary,status)
 SELECT tenant_id,id,'USERNAME',username,'PASSWORD_HASH',$1,true,'ENABLED' FROM sys_users`, string(hash))
	if err != nil {
		return err
	}
	return tx.Commit()
}
