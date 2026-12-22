// 受控命令通过标准输入接收单一申请，测试使用本机专用库的随机模式。
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/provision"
)

// testData 返回无口令的审批内容。
func testData(t *testing.T) []byte {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	in := provision.Input{CustomerKey: "test-command", Name: "命令验收", Kind: "SINGLE", TimeZone: "UTC",
		BookCode: "first", BookName: "主账套", Username: "cli_admin", AdminName: "开通管理员",
		PersonKey: "registration", From: now.Add(-time.Hour), Until: now.Add(time.Hour), Operator: "tester",
		Evidence: "trial-approval", RequestKey: rand.Text()}
	body, err := json.Marshal(in)
	if err != nil {
		t.Fatal("申请序列化失败")
	}
	return body
}

// TestCommandGuard 身份摘要被篡改或未经批准不得触及数据库。
func TestCommandGuard(t *testing.T) {
	data := testData(t)
	var out bytes.Buffer
	cmd := command{out: &out, env: func(string) string { return rand.Text() }, open: func(context.Context, string) (*localdb.Database, error) {
		t.Fatal("未核准命令触及数据库")
		return nil, nil
	}}
	if err := cmd.run(t.Context(), "apply", bytes.NewReader(data)); err == nil {
		t.Fatal("未核准命令被接受")
	}
	// 严格拒绝多份内容、歧义键和从标准输入夹带口令。
	for _, raw := range []string{string(data) + "{}", `{"name":"伪造",` + string(data[1:]), `{"password":"x",` + string(data[1:])} {
		if err := cmd.run(t.Context(), "review", strings.NewReader(raw)); err == nil || out.Len() != 0 {
			t.Fatal("不完整或歧义的审批获得摘要")
		}
	}
}

// testOpen 限定本进程创建的随机测试模式，不接受普通开发库。
func testOpen(ctx context.Context, dsn string) (*localdb.Database, error) {
	db, err := localdb.OpenTest(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if err = db.Prepare(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// TestCommandApply 模拟独立核准后运行实际命令，回执不得含申请人资料或口令。
func TestCommandApply(t *testing.T) {
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("未提供本机隔离测试库")
	}
	var out bytes.Buffer
	opts := map[string]string{"PLAT_PASSWORD": rand.Text(), "PLAT_DSN": dsn}
	cmd := command{out: &out, env: func(name string) string { return opts[name] }, open: testOpen}
	data := testData(t)
	if err := cmd.run(t.Context(), "review", bytes.NewReader(data)); err != nil || len(strings.TrimSpace(out.String())) != 64 {
		t.Fatal("未生成核准比对摘要")
	}
	opts["PLAT_PROVISION_APPROVED_DIGEST"] = strings.TrimSpace(out.String())
	out.Reset()
	err := cmd.run(t.Context(), "apply", bytes.NewReader(data))
	if err != nil || strings.Contains(out.String(), opts["PLAT_PASSWORD"]) || strings.Contains(out.String(), "cli_admin") {
		t.Fatal("开通回执无效或含身份资料")
	}
	verifyReceipt(t, out.Bytes())
}

// verifyReceipt 回执只需首次开通的稳定编号和状态。
func verifyReceipt(t *testing.T, raw []byte) {
	t.Helper()
	var row provision.Receipt
	if json.Unmarshal(raw, &row) != nil || row.State != "ACTIVE" || row.RootOrgID == 0 || row.InitialBookID == 0 || row.AdminUserID == 0 {
		t.Fatal(errors.New("未回读实际开通资源"))
	}
}
