# Makefile for managing the Go microservices project

ifeq ($(OS),Windows_NT)
    IS_WINDOWS := 1
endif

# load environment variables from .env file if it exists
ifneq (,$(wildcard .env))
    include .env
    export
endif

CURRENT_DIR	:= $(patsubst %/,%,$(dir $(abspath $(lastword $(MAKEFILE_LIST)))))
ROOT_DIR	:= $(dir $(realpath $(lastword $(MAKEFILE_LIST))))

SRCS_MK		:= $(foreach dir, app, $(wildcard $(dir)/*/*/Makefile))

.PHONY: help wire gen ent build api openapi init all vendor dep

# show environment variables
env:
	echo "CURRENT_DIR: $(CURRENT_DIR)"
	echo "ROOT_DIR: $(ROOT_DIR)"
	echo "SRCS_MK: $(SRCS_MK)"

# initialize develop environment
init: plugin cli

# install protoc plugin
plugin:
	go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
	go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
	go install github.com/go-kratos/kratos/cmd/protoc-gen-go-http/v2@latest
	go install github.com/go-kratos/kratos/cmd/protoc-gen-go-errors/v2@latest
	go install github.com/google/gnostic/cmd/protoc-gen-openapi@latest
	go install github.com/envoyproxy/protoc-gen-validate@latest
	go install github.com/tx7do/go-wind-toolkit/protoc-gen-go-redact@latest
	go install github.com/tx7do/go-wind-toolkit/protoc-gen-typescript-http@latest

# install cli tools
cli:
	go install github.com/go-kratos/kratos/cmd/kratos/v2@latest
	go install github.com/google/gnostic@latest
	go install github.com/bufbuild/buf/cmd/buf@latest
	go install entgo.io/ent/cmd/ent@latest
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
	go install github.com/tx7do/go-wind-toolkit/gowind/cmd/gow@latest

# download dependencies of module
dep:
	go mod download

# create vendor
vendor:
	go mod vendor

# run tests
test:
	go test ./...

# run coverage tests
cover:
	go test -v ./... -coverprofile=coverage.out

# run static analysis
vet:
	go vet

# run lint
lint:
	golangci-lint run

# generate wire code
wire:
	$(foreach dir, $(dir $(realpath $(SRCS_MK))),\
      cd $(dir);\
      make wire;\
    )

# generate ent code
ent:
	$(foreach dir, $(dir $(realpath $(SRCS_MK))),\
      cd $(dir);\
      make ent;\
    )

# generate code
gen: ent wire api openapi

# generate protobuf api go code
api:
	cd api && \
	buf generate

# generate protobuf api OpenAPI v3 docs.
openapi:
	cd api && \
	buf generate --template buf.admin.openapi.gen.yaml

# generate protobuf api Typescript code
ts:
	cd api && \
	buf generate --template buf.vue-vben.admin.typescript.gen.yaml && \
	buf generate --template buf.vue-element.admin.typescript.gen.yaml && \
	buf generate --template buf.react.admin.typescript.gen.yaml

# build all service applications
build: api openapi
	$(foreach dir, $(dir $(realpath $(SRCS_MK))),\
      cd $(dir);\
      make build;\
    )

# only build all service applications without generating api and openapi
build_only:
	$(foreach dir, $(dir $(realpath $(SRCS_MK))),\
      cd $(dir);\
      make build_only;\
    )

# export configuration to etcd
export:
	cfgexp \
		--type=etcd \
		--addr=localhost:2379 \
		--proj=$(PROJECT_NAME)

# generate & build all service applications
all:
	$(foreach dir, $(dir $(realpath $(SRCS_MK))),\
      cd $(dir);\
      make app;\
    )
