# oshrm 安装说明

`oshrm` 是 HRM 的只读命令行工具。能查四样：本人资料、本人待办、组织、岗位。不能改任何数据。

**现在还不能正式用。** HRM 的 AI 接入默认关着，还没有部署。2027-01-02 在苹果芯片的 Mac 上，用真实的命令行、网页和后端走通过登录、四项查询、翻页、MCP、撤销，以及关闭时的提示，数据全部虚构。

**各个 AI 产品都没试过。** 下面的做法来自它们的官方文档，文档没写明的标「待实测」。

## 1. 放好程序

程序是一个文件，不用另装运行环境。在 `src/cli/oshrm` 下编译：

```sh
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o oshrm .
```

给别的系统编译时，前面加 `GOOS` 和 `GOARCH`：

| 电脑 | GOOS | GOARCH | 试过没有 |
| --- | --- | --- | --- |
| 苹果芯片的 Mac | `darwin` | `arm64` | 对着真实后端完整走过，用的是虚构数据 |
| 英特尔芯片的 Mac | `darwin` | `amd64` | 只编译过，没试过运行 |
| Linux | `linux` | `amd64` | 只编译过，没试过运行 |
| Windows | `windows` | `amd64` | 只编译过，没试过运行。文件名用 `oshrm.exe` |

把编译好的文件放进 `PATH` 里的目录，例如 `~/.local/bin/`。程序没有签名，发给别人时 macOS 和 Windows 可能会拦，怎样分发还没有定。

## 2. 登录

由本人在终端里运行一次，网址向系统管理员要：

```sh
oshrm login --server https://hr.example.com
```

它显示网址和短码。用浏览器打开网址，核对短码和电脑名字，再点「允许」。以后再登录只要 `oshrm login`。

用 `oshrm status` 看登录状态和到期时间。

**登录信息存在哪：**

| 系统 | 存在哪 | 试过没有 |
| --- | --- | --- |
| macOS | 系统钥匙串，名称 `oshrm` | 没试过真的钥匙串，只用假工具试过 |
| Windows | 凭据管理器，名称 `oshrm/login` | 没试过 |
| Linux 桌面，装了 `secret-tool` | 系统密钥环 | 没试过真的，只用假工具试过 |
| 没有上面几样 | `~/.config/oshrm/credentials.json`，只有本人能读 | 试过 |

文件或文件夹的权限被放宽时，程序会拒绝使用，并说明怎么处理。有钥匙串但打不开时会报错，不会悄悄改存成文件。

## 3. 接到 AI 工具

### 3.1 先看你的产品装哪一种

同一个产品**只装一种**，命令行加 Skill，或者 MCP。两种都装时，AI 会随便挑一个，出了问题难查。

| 产品 | 装哪一种 | Skill 放到哪里 | 待实测 |
| --- | --- | --- | --- |
| Codex | Skill | `~/.agents/skills/os-hrm` | 默认能不能联网、读钥匙串 |
| Claude Code | Skill | `~/.claude/skills/os-hrm` | 同上 |
| Kimi Code | Skill | `~/.agents/skills/os-hrm`，也可以放 `~/.kimi-code/skills/os-hrm` | 同上 |
| Z Code | Skill | `~/.agents/skills/os-hrm`，也可以放 `~/.zcode/skills/os-hrm` | 同上，以及运行命令时怎样确认 |
| DeepSeek Harness | Skill | `~/.agents/skills/os-hrm`，也可以放 `~/.dsh/skills/os-hrm` | 同上。它还是预览版，做法可能会变 |
| WorkBuddy | Skill | `~/.workbuddy/skills/os-hrm`，待实测 | 目录来自第三方文章，官方页没有写。运行命令默认要你点同意 |
| 千问办公 | 先试 Skill | `~/.qwenworkcn/skills/os-hrm` | 能不能运行命令，官方文档没有写。不能时改用 MCP，本机 MCP 支不支持也待实测 |
| MiniCode | 待实测 | 待实测 | 要先确认是哪个产品，见下 |
| Claude 桌面端 | MCP，见 3.4 | — | 装好以后能不能用 |

Codex、Kimi Code、Z Code、DeepSeek Harness 都读 `~/.agents/skills`，放一份就够，不要再放到各自的目录。

**MiniCode 有两个可能：** 一个是同名的开源终端助手，一个是名字相近的 MiniMax Code。两个都没查到个人 Skill 目录的官方写法。告诉我们是哪一个，再补做法。

### 3.2 怎么登录

各产品都一样，登录信息存在这台电脑上，不存在 AI 产品里。在一个产品里登录过，同一台电脑上的其他产品也能用。

| 办法 | 怎么做 | 适合 |
| --- | --- | --- |
| 自己先登录 | 照第 2 节，在终端运行一次 `oshrm login` | 全部产品，MCP 只能用这种 |
| 让 AI 发起 | 对它说「登录 HRM」，并告诉它 HRM 的网址。它会给出网址和短码，你在浏览器里核对、点「允许」，再回来告诉它 | 装了 Skill 的产品 |

两种办法都要你本人点「允许」。不要把口令告诉 AI。

### 3.3 放 Skill

把 `skill/os-hrm` 整个文件夹复制过去。只有这一份原稿，改了以后重新复制。macOS 和 Linux 以 `~/.agents/skills` 为例，其他目录照着换：

```sh
mkdir -p ~/.agents/skills
cp -R skill/os-hrm ~/.agents/skills/
```

装好后重新打开产品，说一句「查一下我在 HRM 的岗位」。限制较严的产品可能不让命令联网或读钥匙串，按它的提示只允许 `oshrm` 这一条命令。

### 3.4 用 MCP

`oshrm mcp` 由产品自己启动，通过标准输入输出通信，不打开网络端口。先按第 2 节在终端登录一次，配置里不用写网址和令牌。

**Claude 桌面端**（没试过）：在设置的「Developer」里点「Edit Config」，写入下面内容。已有别的服务时，只加 `oshrm` 这一段。`command` 写程序的完整路径。

```json
{
  "mcpServers": {
    "oshrm": { "command": "/完整路径/oshrm", "args": ["mcp"] }
  }
}
```

配置文件的位置：macOS 是 `~/Library/Application Support/Claude/claude_desktop_config.json`，Windows 是 `%APPDATA%\Claude\claude_desktop_config.json`。改完要完全退出再打开。

有终端的产品不用装 MCP。确实装不了 Skill 时，在它自己的 MCP 配置里填同样的 `command` 和 `args`：

| 产品 | MCP 配置在哪里 | 待实测 |
| --- | --- | --- |
| Codex | `~/.codex/config.toml` 的 `[mcp_servers.oshrm]` | 本机启动的写法 |
| Claude Code | 命令 `claude mcp add`，或项目里的 `.mcp.json` | 同上 |
| Kimi Code | `~/.kimi-code/mcp.json` | 同上 |
| Z Code | `~/.zcode/cli/config.json` 的 `mcp.servers` | 同上 |
| WorkBuddy | `~/.workbuddy/mcp.json`，官方示例就是本机启动 | 装好以后能不能用 |
| 千问办公 | 「扩展」里的「连接器」 | 文档只写了网址的写法，支不支持本机启动 |
| DeepSeek Harness | 没查到 | 全部 |
| MiniCode | 待确认是哪个产品 | 全部 |

支持的协议版本：2026-07-28、2025-11-25、2025-06-18、2025-03-26、2024-11-05。

## 4. 卸载

按顺序做，先撤销再删除：

1. 打开 HRM 网页的「AI 工具」，撤销这台电脑的登录。只有撤销才会让令牌真正失效。
2. 运行 `oshrm logout`，删除本机的登录信息。
3. 删掉放过 Skill 的 `os-hrm` 文件夹，或从 MCP 配置里去掉 `oshrm` 这一段。
4. 删掉程序文件和 `~/.config/oshrm` 文件夹。

`oshrm logout` 会留下 HRM 的网址，方便下次登录。macOS 想连网址也删掉，在「钥匙串访问」里删除名称为 `oshrm` 的一项。

## 5. 常见问题

| 看到什么 | 怎么办 |
| --- | --- |
| 没有登录，或登录已失效 | 重新运行 `oshrm login`。令牌到期、被撤销、改过口令都会这样 |
| AI 接入没有开启 | 找系统管理员。开启以前登录和查询都用不了，原来的登录还在 |
| 没有这项权限 | 组织和岗位现在只有系统管理员能查，多数人查不了是正常的 |
| 短码过期 | 短码 10 分钟有效，重新运行 `oshrm login` |
| 对方的返回不是 HRM 的格式 | 多半是网址写错，或公司网络要先登录 |
| 连不上，提示证书有问题 | 找系统管理员。程序不提供跳过证书检查的办法 |
| 保存登录信息的位置可能被别人读到 | 运行 `oshrm logout`，把提示里的文件夹改成只有自己能读写，再登录 |

全部命令和退出码运行 `oshrm help` 查看。
