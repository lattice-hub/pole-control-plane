---
title: AI 工具与 Pole MCP 接入
tags: [ai, mcp, a2a, skill, marketplace]
links: [storage, cache-layer, api-servers, adr-a2a-agent-registry, adr-console-agent-resource-workbench, adr-pole-self-management-control-loop, adr-ai-resource-environment-binding, skill-marketplace, adr-skill-marketplace-federation]
updated: 2026-12-26
sources: 24
---

# AI 工具与 Pole MCP 接入

## 桌面控制台

AI 工具保留三个独立入口。AI 客户端通过 Pole MCP 调用控制面工具，模型选择与对话由客户端负责。

| 入口 | 任务 | 路由 |
|---|---|---|
| A2A Agent | 注册和发现 Agent Card，查看技能、端点和环境绑定 | `/ai/a2a` |
| MCP 服务 | 管理服务、环境实例、后端绑定和工具目录，查看 Pole 自身的接入信息 | `/ai/mcps` |
| Skill 市场 | 发布、审核、同步和分发 Skill Bundle | `/ai/skills` |

桌面侧栏只承担资源导航。配置文件从配置中心进入，用户在文件内编辑、预览并发布。治理工作台继续负责治理规则。

MCP Server 与 A2A Agent Registry 记录是 Namespace 中的环境实例。跨环境身份由控制面稳定
逻辑定义表达，不使用同名自动聚合；完整模型见 [[adr-ai-resource-environment-binding]]。
逻辑定义与环境绑定通过 `/ai/mcp/v1/definitions` 和 `/ai/a2a/v1/definitions` 管理；详情页
可显式关联旧环境实例，并在同一逻辑定义的可访问环境之间切换。逻辑定义首期直接读取 Store，
环境实例继续使用原有 Registry Cache。

Console 的 A2A 与 MCP 一级页面已使用同一两层信息架构：无环境上下文时默认展示全局逻辑资源
目录，并显示环境覆盖与显式绑定入口；从环境空间携带 `namespace` 进入时默认展示该环境的实际
实例。环境实例创建表单锁定入口环境，MCP 的 Pole 服务候选也限定在同一环境。列表中的环境空间
可返回环境资源工作区；`pole-system` 不进入业务逻辑资源聚合。

存储层接口见 [[storage]]，缓存机制见 [[cache-layer]]，HTTP API 端点见 [[api-servers]]。

---

## MCP 服务器注册中心

### 是什么

MCP（Model Context Protocol，模型上下文协议）是一个开放标准，使 AI 智能体能够发现并调用外部工具。Pole 的 MCP Registry 支持：
- 注册 MCP 服务器（地址、工具、能力）
- 查询已注册的 MCP 服务器（按名称、命名空间、类型过滤）
- 让 AI 智能体通过 Pole 发现可用的 MCP 服务器

### 领域模型（`apis/pkg/types/ai/mcp.go`）

```go
type MCPServer struct {
    ID          string
    Name        string       // 命名空间内唯一
    Namespace   string
    Description string
    Protocol    string       // "http"、"stdio"、"sse"
    Endpoint    string       // URL 或命令
    Type        string       // 服务器分类
    Metadata    map[string]string
    Flag        int          // 0=活跃，1=已删除
    CTime, MTime time.Time
}

type MCPServerTool struct {
    ID          string
    ServerID    string       // 外键，关联 MCPServer
    Name        string
    Description string
    InputSchema string       // JSON Schema
}
```

### 存储（`apis/store/ai.go → MCPServerStore`）

关键方法：
- `CreateMCPServer`、`UpdateMCPServer`、`DeleteMCPServer`
- `GetMCPServer(id)`、`GetMCPServerByName(name, namespace)`
- `GetMoreMCPServers(mtime, firstUpdate)` — 增量缓存同步
- `QueryMCPServers(filter, offset, limit)` — 分页搜索
- 工具管理：`CreateMCPServerTool`、`GetMCPServerToolsByServerID`

### 注册表管理

控制台使用 `GET /ai/mcp/v1/servers` 查询服务，使用 `POST /ai/mcp/v1/servers` 批量登记服务。工具目录由 `GET /ai/mcp/v1/server/tools` 提供。

### 缓存（`pkg/cache/ai/`）

- `MCPServerCache` — 按 ID 和按 `namespace/name` 索引，使用增量更新模式（每隔 1 秒轮询 `mtime`）。

---

## 接入 Pole MCP

1. 在 MCP 服务中定位 `pole-system/pole-control-plane`。独立设计原型在服务详情演示复制 SSE 地址和只读参数。保留 Pole 自身服务与真实工具目录的自动登记。
2. 外部客户端连接 `GET /ai/mcp/v1/sse`，按会话返回的消息地址发送请求。服务端消息路径为 `/ai/mcp/v1/message`。先用 `tools/list` 查看工具，再用 `tools/call` 调用具体工具。
3. 例如使用下面的 `tools/call` 参数读取配置管理状态。它返回该环境的草稿、发布摘要和生效版本。客户端按标签取值与模板渲染走配置文件的“接入方式”。

```json
{
  "name": "get_config_state",
  "arguments": { "environment": "default", "group": "default", "name": "application.yml" }
}
```

协议与工具分别见 `plugin/apiserver/httpserver/aimcp/server.go` 和 `config.go`。接入地址取自部署环境，沿用资源权限校验。外部接入无需在 Console 中配置对话模型。

## A2A Agent Registry

A2A（Agent2Agent）用于 Agent 之间的协作。它与 MCP 的边界是：

- MCP 面向工具和资源调用，适合结构化、相对无状态的能力。
- A2A 面向 Agent 与 Agent 之间的任务协作，适合多轮、长任务、可流式更新或异步回调的场景。

Pole 中的 A2A 首期只做注册与发现，不做完整任务运行时：

- 注册 A2A Agent Card，包括 identity、supported interfaces、skills、capabilities、security 和 raw card JSON。
- 复用现有 namespace、Store、Cache、HTTP 插件和 auth 模式。
- 通过 REST API 和 Console 页面暴露 A2A Agent Registry 管理能力。
- A2A task proxy、SSE streaming 转发和 push notification broker 属于数据面/网关运行时能力，不纳入 pole-control-plane 的 Registry 方案。

### HTTP API（`plugin/apiserver/httpserver/aia2a/`）

接口前缀为 `/ai/a2a/v1`：
- `GET /agents` — 从缓存查询 Agent，支持分页与过滤
- `POST /agents` — 批量创建 Agent
- `PUT /agents` — 批量更新 Agent
- `POST /agents/delete` — 批量软删除 Agent
- `GET /agent/skills` — 按 `agent_id` 或 `agent_name + agent_namespace` 查询技能
- `GET /agents/{id}/card` — 返回原始 Agent Card JSON；无原始 card 时返回 Registry 记录

### 存储与缓存

- `apis/store.A2AAgentStore` 提供 Agent 增删改查、按 `namespace/name` 唯一查询、增量同步、技能查询和分页查询。
- MySQL 表：`a2a_agent`、`a2a_agent_interface`、`a2a_agent_skill`，采用 `flag=1` 软删除和 `mtime` 增量刷新。
- `pkg/cache/ai.A2AAgentCache` 按 ID、`namespace/name` 和 namespace 建索引，并支持 skill tag、协议绑定、后端服务和能力过滤。

### Console 页面（`web/console/src/pages/AI/A2A/`）

A2A 页面与 MCP Registry 页面保持同一交互风格：逻辑资源/环境实例视图、筛选工具栏、主表格、
抽屉编辑和详情页。

页面操作流：
- 逻辑资源页展示跨环境稳定身份、环境覆盖、实例数和版本，并允许显式绑定尚未归属其它定义的环境实例。
- 环境实例页按名称前缀、环境空间、协议绑定、skill tag、后端类型、streaming 和 push 能力筛选 Agent。
- 表格展示名称、环境空间、版本、协议、能力标签、技能数、后端绑定、拉取状态和操作时间。
- 新建/编辑抽屉分为“基础信息”“接入与能力”“技能”“来源与 Card”四段，覆盖 Agent Card 元数据、访问接口、技能声明和原始 card JSON。
- 详情操作只提供“查看 Agent Card”和“查看技能”，不提供 message/task/push 执行按钮，避免把数据面能力误放到控制面。

前端数据流：
- `services/a2a.ts` 对接 `/ai/a2a/v1` REST API。
- `modules/ai/a2a.ts` 管理列表、编辑对象、skills 和 card 详情状态。
- `modules/store.ts` 将 `aiA2A` reducer 注册到全局 store。
- `router/modules/ai.ts` 将 `/ai/a2a` 作为 AI 工具菜单的一等页面暴露。

完整方案背景见 [[adr-a2a-agent-registry]]。

### 更新命名空间

`update_namespaces` 将 `namespaces` 数组交给 `UpdateNamespaces`。每项按 `name` 定位，`comment` 和 `owners` 为字符串，`metadata` 为字符串键值对象。存储采用整组替换，每项均须显式包含以上四个字段。空字符串和空对象表示清空相应值。缺字段、多余字段或类型错误会在调用前拒绝整个请求。业务层沿用原有的批量授权与逐项写入逻辑。

## 设计变更与实现边界

2026-12-26 起移除内置 Agent 工作台。侧栏和页头不再切换工作模式，资源页移除对话入口，工作台会话、工具轨迹、提案确认以及内置服务的 Agent Card 自动登记一并退出设计。外部 A2A Agent 的注册、发现、授权和环境绑定保持原有行为。

系统配置移除工作台专属的模型网关、模型凭证、指令、工具白名单、提案有效期和运行探测。通用系统设置、MCP 服务地址与工具管理独立保留。旧版运行时已从源码移除。旧的草稿与历史记录保留在存储中，通用配置接口仅允许读取和发布已注册的 Console 领域。历史方案见 [[adr-console-agent-resource-workbench]] 和 [[adr-pole-self-management-control-loop]]。

## Skill Marketplace

Skill Marketplace 是 AI 工具下独立于 MCP 与 A2A Card Skill 的发布目录。控制面以
`publisher/name` 管理不可变 SemVer Release，对上传 ZIP 进行 Agent Skills manifest、路径、大小、权限、
SHA-256、Ed25519 签名和基础静态扫描校验；默认使用 MySQL BLOB `BundleStore`，并通过 Pole、HTTP Index
和 GitHub Tag/Release Adapter 将外部版本冻结到本地。Git 手工导入可从不可变 commit 快照识别仓库根 Skill，
或指定目录下的全部一级 Skill；Console 先预览发现结果，再逐项冻结 Bundle 并返回批量摘要。

HTTP 根为 `/api/skill-marketplace`。公共且已发布的目录、详情和精确 Bundle 允许匿名读取；私有 Skill
通过 User、UserGroup、Role grant 控制。Console 路由为 `/ai/skills` 与
`/ai/skills/:publisher/:name`，只管理、审核和安全预览，不执行或安装 Bundle。安装生命周期由独立
`pole-ai` CLI 的内容 Store、lockfile 及 Codex、Claude Code、通用目录 Adapter 负责。完整产品与技术
边界见 [[skill-marketplace]]、[[adr-skill-marketplace-federation]]。

## 相关页面

- [[storage]]
- [[cache-layer]]
- [[api-servers]]
- [[adr-a2a-agent-registry]]
- [[adr-console-agent-resource-workbench]]
- [[adr-pole-self-management-control-loop]]
- [[adr-ai-resource-environment-binding]]
- [[skill-marketplace]]
- [[adr-skill-marketplace-federation]]
