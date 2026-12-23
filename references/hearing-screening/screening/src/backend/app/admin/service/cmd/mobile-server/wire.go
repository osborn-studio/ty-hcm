//go:build wireinject
// +build wireinject

//go:generate go run github.com/google/wire/cmd/wire

package main

import (
	"github.com/google/wire"

	"github.com/go-kratos/kratos/v2"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	"go-wind-admin/app/admin/service/internal/data/providers"
	"go-wind-admin/app/admin/service/internal/server"
	serviceProviders "go-wind-admin/app/admin/service/internal/service/providers"
)

func initMobileApp(*bootstrap.Context) (*kratos.App, func(), error) {
	panic(
		wire.Build(
			providers.MobileProviderSet,
			serviceProviders.ProviderSet,
			server.NewMobileRestServer,
			newMobileApp,
		),
	)
}
