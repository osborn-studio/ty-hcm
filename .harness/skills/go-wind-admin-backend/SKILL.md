---
name: go-wind-admin-backend
description: Use when developing the Go/Kratos backend under src/backend — adding CRUD modules, editing proto/ent/wire/service/repo, running admin-service, or debugging backend issues. Loads the backend CRUD SOP and red-lines.
---

# Go-Wind-Admin 后端开发 Skill

> 本 skill 是后端**操作手册**（CRUD SOP / gow CLI / 红线 / 完整模板）。
> **系统架构与契约**（三层架构 / proto 两层 / 38 repo / 29 service / 端口 / 跨域契约）见蓝图：[`../../constraints/tech_stack/backend.md`](../../constraints/tech_stack/backend.md)

## 何时使用（When to use）

- 新增 CRUD 模块（添加 Product / User / Role 等资源）
- 编辑 proto / ent schema / wire / service / repo 任一层
- 运行 admin-service（`gow run` / `make run`）
- 调试后端（端口 / 依赖 / 生成代码 / Wire 失败）

## 关键红线（违反即返工）

- **生成代码禁区**：`api/gen/go/`、`internal/data/ent/`（除 `ent/schema/` 手写 schema）、`cmd/server/wire_gen.go`、`internal/server/i_file_transfer_http.pb.go` 禁止手改，走 `make api / make ent / make wire`。
- **入口**：`app/admin/service/cmd/server/main.go`（`runApp()` → `bootstrap.RunApp`），**不是** `kratosapp.Run()`。
- **配置 flag**：`-c ./configs`（**不是** `-conf`，**无** `ADMIN_CONF_PATH`）。
- **无 gRPC server**：运行期 HTTP REST `:7788` / SSE `:7789`；proto 源领域层 gRPC-style service 仅供 buf 代码生成，BFF 层是 REST。
- **新增/删除依赖后必须** `make wire`（或 `gow wire`）重生成 `wire_gen.go`。
- **新增业务逻辑必须测试先行（经典 TDD 红-绿-重构）**：repo 层先写 `*_sqlite_test.go`（repo_testkit）、service 层先写 Fake repo 测试，红之前禁止写实现，禁止为转绿修改断言；工作流细则见 `.harness/constraints/TECH_STACK.md`（TDD 工作流）。

---
## CRUD 开发 SOP（11 步配方 + gow CLI + 完整模板）

> **gRPC server 表述澄清（P10 口径）**：运行期无 gRPC server；proto 源领域层（§3.1）定义 gRPC-style service（"纯 gRPC service"）仅供 buf 代码生成（生成 `XxxServiceServer` 接口与 Stub），BFF 层是 REST。HTTP REST `:7788`、SSE `:7789`，无任何 gRPC server 监听端口。

> **示例域标注**：以下以示例域 `catalog` 的 Product 为例演示完整流程；本项目实际 9 源领域见本文 §3（admin / audit / authentication / dict / identity / internal_message / permission / storage / task），**无 `catalog` 域**，Product 仅作教学示例。

### 11.1 Proto 两层架构示意

```
源领域层 (如 permission/service/v1/)          BFF 层 (如 admin/service/v1/)
├── 消息定义 (message)                        ├── REST Service 定义
├── gRPC Service 定义 (无 HTTP 注解)     →     ├── 带 google.api.http 路由注解
└── 完整 CRUD + 业务 RPC                      └── 可裁剪 API 面积，按需暴露
```

- **源领域层**：定义消息类型 + 完整 gRPC Service（不带 `google.api.http` 注解），提供全部 RPC 方法。
- **BFF 层（admin）**：定义 REST Service（带 `google.api.http` 注解），import 源领域消息类型，只暴露前端需要的接口。

### 11.2 CRUD 完整流程概览（11 步）

```
1. 源领域: 定义消息 + gRPC Service
2. BFF 层: 定义 REST Service (带 HTTP 路由)
3. 生成 Go 代码
4. 创建 Ent Schema → 5. 生成 Ent 代码
6. 创建 Repository → 7. 创建 Service → 8. 注册到 Server
9. 更新 Wire → 10. 重新生成 → 11. 验证
```

每步操作要点：

| Step | 操作 | 关键点 |
|---|---|---|
| 1 | 源领域 proto（message + gRPC service） | 不带 `google.api.http` 注解；放 `api/protos/<domain>/service/v1/` |
| 2 | BFF REST proto | import 源领域消息；带 `google.api.http`；按需裁剪（Count/BatchCreate 可不暴露） |
| 3 | 生成 Go | `gow api` 或 `make api && make openapi` |
| 4 | Ent Schema | 放 `internal/data/ent/schema/`；`.Optional()` 对应 proto `optional` |
| 5 | 生成 Ent | `gow ent` 或 `gow ent admin` 或 `make ent` |
| 6 | Repository | go-crud 9 泛型 + CopierMapper + 时间转换器；参照 `api_repo.go` |
| 7 | Service | 实现 proto 接口；`auth.FromContext(ctx)` 取操作人；中英双语注释 |
| 8 | 注册 Server | `rest_server.go` 加参数 + `RegisterXxxServiceHTTPServer` |
| 9 | Wire ProviderSet | `data/providers/wire_set.go` + `service/providers/wire_set.go` |
| 10 | 重新生成 Wire | `gow wire` 或 `cd app/admin/service && make wire` |
| 11 | 验证 | `gow run` → http://localhost:7788/docs |

### 11.3 Step 1 — 源领域层 proto（示例 product.proto）

```protobuf
// api/protos/catalog/service/v1/product.proto
syntax = "proto3";
package catalog.service.v1;

import "gnostic/openapi/v3/annotations.proto";
import "google/protobuf/empty.proto";
import "google/protobuf/timestamp.proto";
import "google/protobuf/field_mask.proto";
import "pagination/v1/pagination.proto";

// 产品管理服务 (gRPC)
service ProductService {
  rpc List (pagination.PagingRequest) returns (ListProductResponse) {}
  rpc Count (pagination.PagingRequest) returns (CountProductResponse) {}
  rpc Get (GetProductRequest) returns (Product) {}
  rpc Create (CreateProductRequest) returns (google.protobuf.Empty) {}
  rpc Update (UpdateProductRequest) returns (google.protobuf.Empty) {}
  rpc Delete (DeleteProductRequest) returns (google.protobuf.Empty) {}
}

message Product {
  optional uint32 id = 1 [json_name = "id", (gnostic.openapi.v3.property) = {description: "产品ID"}];
  optional string name = 2 [json_name = "name", (gnostic.openapi.v3.property) = {description: "产品名称"}];
  optional string description = 3 [json_name = "description", (gnostic.openapi.v3.property) = {description: "产品描述"}];
  optional uint32 status = 4 [json_name = "status", (gnostic.openapi.v3.property) = {description: "状态"}];

  optional uint32 created_by = 100 [json_name = "createdBy", (gnostic.openapi.v3.property) = {description: "创建者ID"}];
  optional uint32 updated_by = 101 [json_name = "updatedBy", (gnostic.openapi.v3.property) = {description: "更新者ID"}];
  optional google.protobuf.Timestamp created_at = 200 [json_name = "createdAt", (gnostic.openapi.v3.property) = {description: "创建时间"}];
  optional google.protobuf.Timestamp updated_at = 201 [json_name = "updatedAt", (gnostic.openapi.v3.property) = {description: "更新时间"}];
}

message ListProductResponse {
  repeated Product items = 1;
  uint64 total = 2;
}

message GetProductRequest {
  oneof query_by {
    uint32 id = 1 [json_name = "id"];
  }
  optional google.protobuf.FieldMask view_mask = 100 [json_name = "viewMask"];
}

message CreateProductRequest {
  Product data = 1;
}

message UpdateProductRequest {
  uint32 id = 1;
  Product data = 2;
  google.protobuf.FieldMask update_mask = 3 [json_name = "updateMask"];
  optional bool allow_missing = 4 [json_name = "allowMissing"];
}

message DeleteProductRequest {
  oneof query_by {
    uint32 id = 1 [json_name = "id"];
  }
}

message CountProductResponse {
  uint64 count = 1;
}
```

### 11.4 Step 2 — BFF 层 REST proto（示例 i_product.proto）

```protobuf
// api/protos/admin/service/v1/i_product.proto
syntax = "proto3";
package admin.service.v1;

import "google/api/annotations.proto";
import "google/protobuf/empty.proto";
import "pagination/v1/pagination.proto";
import "catalog/service/v1/product.proto";

// 产品管理服务 (REST)
service ProductService {
  rpc List (pagination.PagingRequest) returns (catalog.service.v1.ListProductResponse) {
    option (google.api.http) = { get: "/admin/v1/products" };
  }
  rpc Get (catalog.service.v1.GetProductRequest) returns (catalog.service.v1.Product) {
    option (google.api.http) = { get: "/admin/v1/products/{id}" };
  }
  rpc Create (catalog.service.v1.CreateProductRequest) returns (google.protobuf.Empty) {
    option (google.api.http) = { post: "/admin/v1/products" body: "*" };
  }
  rpc Update (catalog.service.v1.UpdateProductRequest) returns (google.protobuf.Empty) {
    option (google.api.http) = { put: "/admin/v1/products/{id}" body: "*" };
  }
  rpc Delete (catalog.service.v1.DeleteProductRequest) returns (google.protobuf.Empty) {
    option (google.api.http) = { delete: "/admin/v1/products/{id}" };
  }
  // 裁剪说明: 源领域有 Count RPC，但 BFF 层可选择性不暴露
}
```

**裁剪原则**：BFF 层只暴露前端需要的 RPC，源领域中的 `Count`、`BatchCreate` 等方法可不在 REST 层暴露。

### 11.5 Step 4 — Ent Schema（示例 product.go）

```go
// app/admin/service/internal/data/ent/schema/product.go
package schema

import (
    "entgo.io/ent"
    "entgo.io/ent/dialect/entsql"
    "entgo.io/ent/schema"
    "entgo.io/ent/schema/field"
)

type Product struct {
    ent.Schema
}

func (Product) Annotations() []schema.Annotation {
    return []schema.Annotation{
        entsql.Annotation{Table: "product"},
    }
}

func (Product) Fields() []ent.Field {
    return []ent.Field{
        field.Uint32("id"),
        field.String("name").Optional().Default(""),
        field.String("description").Optional().Default(""),
        field.Uint32("status").Optional().Default(0),
        field.Uint32("created_by").Optional().Default(0),
        field.Uint32("updated_by").Optional().Default(0),
        field.Time("created_at").Optional(),
        field.Time("updated_at").Optional(),
    }
}

func (Product) Edges() []ent.Edge {
    return nil
}
```

### 11.6 Step 6 — Repository（product_repo.go 完整模板）

> **模板自洽修正（P8 标注）**：原 add-crud-feature.md 的 `product_repo.go` 方法体引用了 `adminV1.ErrorInternalServerError` / `adminV1.ErrorBadRequest`，但 import 块缺失。本模板已在 import 中补上 `adminV1 "go-wind-admin/api/gen/go/admin/service/v1"`，复制即可编译。

```go
// app/admin/service/internal/data/product_repo.go
package data

import (
    "context"
    "time"

    "entgo.io/ent/dialect/sql"
    "github.com/go-kratos/kratos/v2/log"
    "github.com/tx7do/kratos-bootstrap/bootstrap"

    paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
    entCrud "github.com/tx7do/go-crud/entgo"

    "github.com/tx7do/go-utils/copierutil"
    "github.com/tx7do/go-utils/mapper"

    adminV1 "go-wind-admin/api/gen/go/admin/service/v1" // 补全：repo 抛 adminV1 错误码必需
    "go-wind-admin/app/admin/service/internal/data/ent"
    "go-wind-admin/app/admin/service/internal/data/ent/product"
    "go-wind-admin/app/admin/service/internal/data/ent/predicate"
    pb "go-wind-admin/api/gen/go/catalog/service/v1"
)

type ProductRepo struct {
    entClient *entCrud.EntClient[*ent.Client]
    log       *log.Helper

    mapper     *mapper.CopierMapper[pb.Product, ent.Product]
    repository *entCrud.Repository[
        // Ent 生成的 9 种泛型类型，顺序固定不可调换
        ent.ProductQuery, ent.ProductSelect,       // Query, Select
        ent.ProductCreate, ent.ProductCreateBulk,   // Create, CreateBulk
        ent.ProductUpdate, ent.ProductUpdateOne,    // Update, UpdateOne
        ent.ProductDelete,                          // Delete
        predicate.Product,                          // Predicate
        pb.Product, ent.Product,                    // DTO, Entity
    ]
}

func NewProductRepo(
    ctx *bootstrap.Context,
    entClient *entCrud.EntClient[*ent.Client],
) *ProductRepo {
    r := &ProductRepo{
        entClient: entClient,
        log:       ctx.NewLoggerHelper("repo/product"),
        mapper:    mapper.NewCopierMapper[pb.Product, ent.Product](),
    }

    r.repository = entCrud.NewRepository[
        ent.ProductQuery, ent.ProductSelect,
        ent.ProductCreate, ent.ProductCreateBulk,
        ent.ProductUpdate, ent.ProductUpdateOne,
        ent.ProductDelete,
        predicate.Product,
        pb.Product, ent.Product,
    ](r.mapper)

    // 注册时间类型转换器（必须）
    r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
    r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
    // 有 enum 字段时额外注册：mapper.NewEnumTypeConverter(...)

    return r
}

// Count 统计数量
func (r *ProductRepo) Count(ctx context.Context, req *paginationV1.PagingRequest) (*pb.CountProductResponse, error) {
    builder := r.entClient.Client().Product.Query()
    whereSelectors, _, err := r.repository.BuildListSelectorWithPaging(builder, req)
    if err != nil {
        return nil, err
    }
    if len(whereSelectors) != 0 {
        builder.Modify(whereSelectors...)
    }
    count, err := builder.Count(ctx)
    if err != nil {
        r.log.Errorf("query product count failed: %s", err.Error())
        return nil, adminV1.ErrorInternalServerError("query product count failed")
    }
    return &pb.CountProductResponse{Count: uint64(count)}, nil
}

// List 分页查询列表
func (r *ProductRepo) List(ctx context.Context, req *paginationV1.PagingRequest) (*pb.ListProductResponse, error) {
    if req == nil {
        return nil, adminV1.ErrorBadRequest("invalid parameter")
    }
    builder := r.entClient.Client().Product.Query()
    ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
    if err != nil {
        return nil, err
    }
    if ret == nil {
        return &pb.ListProductResponse{Total: 0, Items: nil}, nil
    }
    return &pb.ListProductResponse{Total: ret.Total, Items: ret.Items}, nil
}

// Get 查询详情
func (r *ProductRepo) Get(ctx context.Context, req *pb.GetProductRequest) (*pb.Product, error) {
    if req == nil {
        return nil, adminV1.ErrorBadRequest("invalid parameter")
    }
    builder := r.entClient.Client().Product.Query()
    var whereCond []func(s *sql.Selector)
    switch req.QueryBy.(type) {
    default:
    case *pb.GetProductRequest_Id:
        whereCond = append(whereCond, product.IDEQ(req.GetId()))
    }
    dto, err := r.repository.Get(ctx, builder, req.GetViewMask(), whereCond...)
    if err != nil {
        return nil, err
    }
    return dto, err
}

// Create 创建
func (r *ProductRepo) Create(ctx context.Context, req *pb.CreateProductRequest) error {
    if req == nil || req.Data == nil {
        return adminV1.ErrorBadRequest("invalid parameter")
    }
    builder := r.entClient.Client().Product.Create().
        SetNillableName(req.Data.Name).
        SetNillableDescription(req.Data.Description).
        SetNillableStatus(req.Data.Status).
        SetNillableCreatedBy(req.Data.CreatedBy).
        SetCreatedAt(time.Now())
    if err := builder.Exec(ctx); err != nil {
        r.log.Errorf("insert product failed: %s", err.Error())
        return adminV1.ErrorInternalServerError("insert product failed")
    }
    return nil
}

// Update 更新
func (r *ProductRepo) Update(ctx context.Context, req *pb.UpdateProductRequest) error {
    if req == nil || req.Data == nil {
        return adminV1.ErrorBadRequest("invalid parameter")
    }
    builder := r.entClient.Client().Debug().Product.Update()
    err := r.repository.UpdateX(ctx, builder, req.Data, req.GetUpdateMask(),
        func(dto *pb.Product) {
            builder.
                SetNillableName(req.Data.Name).
                SetNillableDescription(req.Data.Description).
                SetNillableStatus(req.Data.Status).
                SetNillableUpdatedBy(req.Data.UpdatedBy).
                SetUpdatedAt(time.Now())
        },
        func(s *sql.Selector) {
            s.Where(sql.EQ(product.FieldID, req.GetId()))
        },
    )
    return err
}

// Delete 删除
func (r *ProductRepo) Delete(ctx context.Context, req *pb.DeleteProductRequest) error {
    if req == nil {
        return adminV1.ErrorBadRequest("invalid parameter")
    }
    builder := r.entClient.Client().Debug().Product.Delete()
    _, err := r.repository.Delete(ctx, builder, func(s *sql.Selector) {
        s.Where(sql.EQ(product.FieldID, req.GetId()))
    })
    if err != nil {
        r.log.Errorf("delete product failed: %s", err.Error())
        return adminV1.ErrorInternalServerError("delete product failed")
    }
    return nil
}
```

### 11.7 go-crud 9 泛型签名与 Repository 组合说明

`Repository` 的 9 个泛型参数对应 Ent 生成的类型，**顺序固定不可调换**：

```
Query, Select, Create, CreateBulk, Update, UpdateOne, Delete, Predicate, Entity
                                                                  (注：DTO + Entity 共同传入，构成 9 泛型 + DTO/Entity 组合)
```

声明模板（以 Product 为例）：

```go
repository *entCrud.Repository[
    ent.ProductQuery, ent.ProductSelect,       // 1.Query  2.Select
    ent.ProductCreate, ent.ProductCreateBulk,  // 3.Create 4.CreateBulk
    ent.ProductUpdate, ent.ProductUpdateOne,   // 5.Update 6.UpdateOne
    ent.ProductDelete,                         // 7.Delete
    predicate.Product,                         // 8.Predicate
    pb.Product, ent.Product,                   // DTO, Entity（构成泛型组合）
]
```

**go-crud 关键概念**：

- **CopierMapper**：自动完成 Ent Entity ↔ Protobuf DTO 双向转换，通过注册 `ConverterPair` 处理类型差异。
- **时间转换器（必须注册）**：`TimeStringConverterPair` + `TimeTimestamppbConverterPair` 处理 `time.Time` ↔ `Timestamp`。
- **枚举转换器**：有 enum 字段时需用 `mapper.NewEnumTypeConverter` 注册。
- **ListWithPaging**：传入 `builder` 和 `builder.Clone()` 两个 builder，自动处理分页、排序、搜索。
- **UpdateX**：支持 `FieldMask` 部分更新，第二个回调函数用于设置 WHERE 条件；配合 `AllowMissing` 可 upsert。

### 11.8 Step 7 — Service（product_service.go，Create 完整 + auth.FromContext）

```go
// app/admin/service/internal/service/product_service.go
package service

import (
    "context"

    "github.com/go-kratos/kratos/v2/log"
    "github.com/tx7do/go-utils/trans"
    "github.com/tx7do/kratos-bootstrap/bootstrap"
    "google.golang.org/protobuf/types/known/emptypb"

    pb "go-wind-admin/api/gen/go/catalog/service/v1"
    adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
    "go-wind-admin/app/admin/service/internal/data"
    "go-wind-admin/pkg/middleware/auth"
)

type ProductService struct {
    adminV1.UnimplementedProductServiceHTTPServer

    repo *data.ProductRepo
    log  *log.Helper
}

func NewProductService(
    ctx *bootstrap.Context,
    repo *data.ProductRepo,
) *ProductService {
    return &ProductService{
        repo: repo,
        log:  ctx.NewLoggerHelper("service/product"),
    }
}

func (s *ProductService) Create(ctx context.Context, req *pb.CreateProductRequest) (*emptypb.Empty, error) {
    if req == nil || req.Data == nil {
        return nil, adminV1.ErrorBadRequest("invalid parameter")
    }
    operator, err := auth.FromContext(ctx)
    if err != nil {
        return nil, err
    }
    req.Data.CreatedBy = trans.Ptr(operator.UserId)
    if err = s.repo.Create(ctx, req); err != nil {
        return nil, err
    }
    return &emptypb.Empty{}, nil
}

// List / Get / Update / Delete 方法参照 api_service.go 模式实现
```

### 11.9 Step 8 — 注册到 rest_server.go（两步）

编辑 `app/admin/service/internal/server/rest_server.go`：

1. **参数注入**：在 `NewRestServer` 构造函数参数中添加 `productService *service.ProductService`。
2. **注册 handler**：在函数体注册 `adminV1.RegisterProductServiceHTTPServer(srv, productService)`。

### 11.10 Step 9 — Wire ProviderSet 示例

> **ProviderSet 代码示例**（来源 C `src/backend/CLAUDE.md` 独有，补全至此）。每层 `providers/wire_set.go` 定义 ProviderSet，入口 `cmd/server/wire.go` 合并三层后由 Wire 生成 `wire_gen.go`：

```go
// service/providers/wire_set.go
var ProviderSet = wire.NewSet(
    service.NewProductService,
    service.NewUserService,
    // ... 其他 Service
)
```

CRUD 新增 Product 需更新两处 ProviderSet：

```go
// data/providers/wire_set.go
data.NewProductRepo,

// service/providers/wire_set.go
service.NewProductService,
```

### 11.11 构建与运行

#### 前置条件

- Go 1.25.7（见 §0；早期文档曾标注更低版本下限，已统一为当前实际版本 1.25.7）
- Docker & Docker Compose（可选，用于依赖服务）
- buf CLI（Protobuf 代码生成）
- gow CLI（GoWind Toolkit，可选但推荐）

#### 环境初始化

```bash
# 安装 protoc 插件和 CLI 工具
make init

# 或分别安装
make plugin   # 安装 protoc-gen-go 等插件
make cli      # 安装 kratos, buf, ent, golangci-lint 等工具

# 安装 gow CLI（GoWind 一站式工具集）
go install github.com/tx7do/go-wind-toolkit/gowind/cmd/gow@latest
```

#### gow CLI 命令表（三类）

`gow` 是 GoWind 项目一站式 CLI，**所有 `gow` 命令均可在项目任意目录执行**，无需切到特定路径。

**代码生成**：

| 命令 | 说明 |
|---|---|
| `gow api` | 生成所有服务的 Protobuf & API 代码（自动遍历所有 buf 配置） |
| `gow ent` | 生成所有服务的 Ent 代码 |
| `gow ent admin` | 仅生成 admin 服务的 Ent 代码 |
| `gow wire` | 生成所有服务的 Wire 依赖注入代码 |
| `gow wire admin` | 仅生成 admin 服务的 Wire 代码 |
| `gow generate` | 交互式从数据库生成完整 CRUD 代码 |
| `gow generate --dsn "$EXAMPLE_DSN" --service admin --orm ent` | 从数据库一键生成 CRUD 代码 |

**项目管理**：

| 命令 | 说明 |
|---|---|
| `gow new myproject` | 创建新项目 |
| `gow add service admin -s rest` | 添加 REST 微服务 |
| `gow run` | 在服务目录下运行当前服务 |
| `gow run admin` | 运行指定服务 |
| `gow version` | 查看版本 |

**微服务演进**：

```bash
# 从 admin 服务提取 role 模块到 user 服务（目标服务不存在时自动创建）
gow extract admin user -o role

# 提取多个实体
gow extract admin user -o role,permission

# 保留源文件（默认删除）
gow extract admin user -o role --keep-source
```

#### Make 命令表（13 行，需在 `backend/` 根目录执行）

| 命令 | 说明 |
|---|---|
| `make api` | 生成 Protobuf Go 代码 |
| `make openapi` | 生成 OpenAPI 文档 |
| `make ts` | 生成前端 TypeScript 类型 |
| `make ent` | 生成 Ent ORM 代码 |
| `make wire` | 生成 Wire 依赖注入代码 |
| `make gen` | 一键生成（ent + wire + api + openapi） |
| `make build` | 构建（含 api + openapi 生成） |
| `make build_only` | 仅构建，不生成代码 |
| `make test` | 运行测试 |
| `make cover` | 运行覆盖率测试 |
| `make lint` | 运行 golangci-lint |
| `make vet` | 运行 go vet |
| `make all` | 生成 + 构建 |

#### configs 配置文件说明（6 个）

位于 `app/admin/service/configs/`，详细键值见 §5.2：

| 文件 | 用途 |
|---|---|
| `server.yaml` | HTTP / Asynq / SSE 服务器配置（HTTP :7788、SSE :7789） |
| `data.yaml` | 数据库连接配置（PostgreSQL + Redis） |
| `auth.yaml` | 认证（JWT HS256）+ 授权配置 |
| `logger.yaml` | 日志配置 |
| `oss.yaml` | 对象存储（MinIO）配置 |
| `client.yaml` | gRPC 客户端模板（基本未用） |

#### Docker 部署

```bash
# 构建镜像
make docker

# Docker Compose 全栈启动（admin-service + postgres/redis/minio）
make docker-up

# 停止服务
make docker-down

# 仅启动依赖（admin-service 本地 make run 调试时用）
make docker-libs
```

#### 测试命令

```bash
# 运行所有测试
make test

# 带覆盖率
make cover

# 运行指定包的测试
go test ./app/admin/service/internal/data/...
go test ./pkg/...
```

#### 常见问题（4 条排查）

1. **Wire 生成失败**：确保所有 ProviderSet 中引用的构造函数签名正确（参见 §11.10）。
2. **Ent 生成失败**：检查 schema 文件是否在 `internal/data/ent/schema/` 目录。
3. **Protobuf 生成失败**：确保安装了 buf CLI 且 `api/buf.yaml` 配置正确。
4. **数据库连接失败**：检查 `configs/data.yaml` 和 Docker 服务状态（postgres:5432 / redis:6379）。

#### Step 10-11：重新生成 Wire 并验证

```bash
# 重新生成 Wire（新增/删除依赖后必须）
gow wire            # 推荐
# 或
cd app/admin/service && make wire

# 运行服务（无需先构建）
gow run             # 推荐
# 或
cd app/admin/service && make run

# 访问 Swagger 验证新接口
# http://localhost:7788/docs
```

### 11.12 CRUD 关键注意事项（清单）

- **Ent 可选字段**使用 `.Optional()`，对应 proto 的 `optional` 关键字。
- **Update 操作**支持 `FieldMask` 部分更新，使用 `SetNillable*` 方法。
- **错误码**使用各领域包定义的 `adminV1.ErrorXxx` / `<domain>V1.ErrorXxx`，**不要**裸抛 `errors.New`。
- **日志命名**遵循 `模块/子模块` 格式（如 `repo/product`、`service/product`）。
- **新建文件后**必须运行 `make wire`（或 `gow wire`）重新生成依赖注入代码。
- **禁止手改**生成代码：`wire_gen.go`、`api/gen/go/`、`internal/data/ent/`（除 `ent/schema/` 手写 schema）、`internal/server/i_file_transfer_http.pb.go`。
