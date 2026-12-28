// 正式装配缺少用途计期、范围核对或临时件互斥时识别必须明确停用。
package service

import (
	"context"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// clock22 只满足用途计期接口，用于构造最小资料守卫。
type clock22 struct{}

// Classify 不读取真实用途。
func (clock22) Classify(context.Context, *ent.Tx, []data.PurgeUse) (map[data.PurgeUse]data.PurgeDecision, error) {
	return nil, nil
}

// scopes22 只满足范围核对接口。
func scopes22(context.Context, *ent.Tx, []data.SecretLink) (map[data.SecretLink]per.PurgeScope, error) {
	return nil, nil
}

// readyRepo22 构造带全部资料守卫的隔离仓储。
func readyRepo22() data.SecretRepo {
	return data.SecretRepo{DB: &ent.Client{}, Keys: new(data.SecretKeys),
		Uses: data.UseGuard{Clock: clock22{}, Scopes: scopes22},
		Jobs: data.MaterialJobs{WithParts: func(context.Context, int64, func(context.Context) error) error { return nil }}}
}

// guardCase22 描述一个缺失资料守卫的隔离场景。
type guardCase22 struct {
	name   string                 // 场景名称
	mutate func(*data.SecretRepo) // 移除指定守卫
}

// guardCases22 覆盖 Uses 各字段和 Jobs 临时件互斥的逐项缺失。
var guardCases22 = []guardCase22{
	{"uses-missing", func(r *data.SecretRepo) { r.Uses = data.UseGuard{} }},
	{"clock-missing", func(r *data.SecretRepo) { r.Uses.Clock = nil }},
	{"scopes-missing", func(r *data.SecretRepo) { r.Uses.Scopes = nil }},
	{"jobs-missing", func(r *data.SecretRepo) { r.Jobs = data.MaterialJobs{} }},
	{"with-parts-missing", func(r *data.SecretRepo) { r.Jobs.WithParts = nil }},
}

// TestPER0022MaterialsGuard 任一守卫缺失都停用显示与后台扫描。
func TestPER0022MaterialsGuard(t *testing.T) {
	ready := readyRepo22()
	if !recognitionMaterialsReady(ready) {
		t.Fatal("完整资料守卫被误判缺失")
	}
	for _, tc := range guardCases22 {
		t.Run(tc.name, func(t *testing.T) { checkGuardCase22(t, ready, tc) })
	}
	checkGuardReady22(t, ready)
}

// checkGuardCase22 核对缺失单一守卫时平台配置明确停用。
func checkGuardCase22(t *testing.T, ready data.SecretRepo, tc guardCase22) {
	t.Helper()
	repo := ready
	tc.mutate(&repo)
	platform := &Platform{recognition: LocalRecognition{Enabled: true, Version: "PP-TEST", Slots: 3}}
	platform.Materials = func(int64) data.SecretRepo { return repo }
	cfg := platform.RecognitionConfig()
	if cfg.Enabled || cfg.Reader != nil || cfg.Version != "MANUAL" || cfg.Slots != 3 {
		t.Fatalf("缺少守卫仍显示启用: %+v", cfg)
	}
}

// checkGuardReady22 核对守卫齐全时保持启用，未装仓储时仍停用。
func checkGuardReady22(t *testing.T, ready data.SecretRepo) {
	t.Helper()
	platform := &Platform{recognition: LocalRecognition{Enabled: true, Version: "PP-TEST", Slots: 3}}
	platform.Materials = func(int64) data.SecretRepo { return ready }
	if cfg := platform.RecognitionConfig(); !cfg.Enabled || cfg.Version != "PP-TEST" {
		t.Fatal("完整守卫下错误停用")
	}
	// 全局探测不要求企业密钥，避免正式装配在租户 0 被误停用。
	probe := ready
	probe.Keys = nil
	platform.Materials = func(int64) data.SecretRepo { return probe }
	if cfg := platform.RecognitionConfig(); !cfg.Enabled {
		t.Fatal("全局守卫齐全却被探测租户密钥误停用")
	}
	if recognitionMaterialsReady(probe) {
		t.Fatal("已选企业入口缺少密钥仍被放行")
	}
	platform.Materials = nil
	if cfg := platform.RecognitionConfig(); cfg.Enabled || cfg.Version != "MANUAL" {
		t.Fatal("未装资料仓储时仍显示启用")
	}
}
