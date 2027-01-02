#!/usr/bin/env bash
# db-init.sh：数据库第一次初始化时由官方镜像自动执行一次。已有数据时不会执行。
# 建后端登录角色、业务库、独立模式和库标记，以及装结构许可要求的“已停用旧角色”。
# 表不能放进 public：btree_gist 的函数也在 public，会被算进结构指纹，装结构时对不上。
set -Eeuo pipefail

# 名称只允许小写字母、数字和下划线，口令通过变量传给 psql，不拼进命令。
[[ ${HRM_DB_NAME:-} =~ ^[a-z][a-z0-9_]{1,40}$ ]] || { echo '数据库名不合法' >&2; exit 1; }
[[ ${HRM_DB_USER:-} =~ ^[a-z][a-z0-9_]{1,40}$ ]] || { echo '登录名不合法' >&2; exit 1; }
[[ ${HRM_STAGE:-} =~ ^(trial|production)$ ]] || { echo '环境类别不合法' >&2; exit 1; }
[ "${#HRM_DB_PASSWORD}" -ge 20 ] || { echo '后端数据库口令至少 20 位' >&2; exit 1; }

# 后端角色没有超级权限，只拥有自己的库。hrm_retired 不能登录，只用来满足许可里的停用证明。
psql -X -v ON_ERROR_STOP=1 -U postgres -d postgres \
  -v db="$HRM_DB_NAME" -v usr="$HRM_DB_USER" -v mark="$HRM_STAGE" <<'SQL'
\getenv pw HRM_DB_PASSWORD
SET log_statement = 'none';
CREATE ROLE :"usr" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD :'pw';
CREATE ROLE hrm_retired NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE;
CREATE DATABASE :"db" OWNER :"usr" TEMPLATE template0 ENCODING 'UTF8';
REVOKE ALL ON DATABASE :"db" FROM PUBLIC;
-- 库标记写在数据库一侧。后端连上后会核对，能挡住试用站误连正式库。
ALTER DATABASE :"db" SET search_path = hrm, public;
ALTER DATABASE :"db" SET plat.mark = :'mark';
SQL

# 进入业务库装扩展、建模式。扩展留在 public，业务表全部进 hrm。
psql -X -v ON_ERROR_STOP=1 -U postgres -d "$HRM_DB_NAME" -v usr="$HRM_DB_USER" <<'SQL'
CREATE EXTENSION btree_gist WITH SCHEMA public;
CREATE SCHEMA hrm AUTHORIZATION :"usr";
SQL
