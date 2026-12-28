//go:build wireinject

// 本地服务使用编译期注入，禁止运行时手工组装依赖。
package main

import (
	"github.com/google/wire"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminchange"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
)

// wireServer 会话、账号与角色服务在本进程中各构造一次。
func wireServer(db *ent.Client, key string, mode directory.Mode) (serverBundle, error) {
	wire.Build(identity.New, directory.NewWithMode, roles.New, accounts.New, allocation.New, adminchange.New, wire.Struct(new(service.Management), "*"), service.NewPlatform, service.InstalledRecognition, data.InstalledPersonnelKeys, server.PersonnelMaterials, server.PersonnelServer, wire.Struct(new(serverBundle), "*"))
	return serverBundle{}, nil
}
