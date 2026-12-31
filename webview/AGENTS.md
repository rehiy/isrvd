# AGENTS.md — isrvd Webview 前端规范

> 适用于 `webview/` 前端代码；通用规则仍以 `../AGENTS.md` 为准。

## 0) 开工前：常见任务路径

先按目录定位文件，再按任务读对应小节，改完执行该任务的自检命令（完整命令见文末 `2) 前端质量门禁`）。

### 0.1 目录地图（新文件放哪里）

```text
webview/src/
├── app.vue                 应用根组件（全局 header、侧边栏、路由出口）
├── main.ts                 入口：createPinia() → portal = usePortal() → 注入路由守卫
├── router/index.ts         路由表与守卫
├── views/<模块>/           页面，按后端模块分目录：docker / swarm / apisix / caddy /
│                           compose / cron / local / node / overview / ssh / system / account
├── component/              跨页复用组件：modal.vue（BaseModal）、page-search.vue、
│                           toggle-card.vue、confirm.vue、dropdown.vue、combobox.vue、
│                           option-multi-select.vue、icon-select.vue、node-switcher.vue、
│                           user-menu.vue、toolbar-links.vue、navigation.vue、notification.vue、
│                           locale-switch.vue、page-state.vue、detail-toolbar.vue、resource-tabs.vue
│                           子目录：terminal/、explorer/、copilot/
├── service/
│   ├── api.ts              ApiService 单例，后端调用的唯一出口
│   ├── client.ts           axios 实例（http / httpBlob）、HttpClient 接口与 APIResponse<T>（响应拦截器已解包）
│   ├── types.ts            统一 `export *`
│   └── types/<域>.ts       按域拆分的类型：docker / swarm / apisix / caddy / compose /
│                           cron / system / account / overview / filer / ssh / local / node
├── helper/                 通用函数：format.ts（含 POLL_INTERVAL）、monitor.ts、chart.ts、
│                           dom.ts、file.ts、node.ts、portmap.ts、theme.ts、webauthn.ts、log.ts、
│                           apisix.ts、oidc.ts、copilot/
├── locales/                国际化：index.ts（翻译入口，自动发现语言）、types.ts（LanguageModule）、messages/<code>.ts（一种语言一个文件）
├── stores/                 Pinia：index.ts（usePortal）、portal.ts、auth.ts、system.ts、
│                           ui.ts、node.ts、locale.ts、copilot.ts；config.ts 是页面级配置草稿 store，不进 portal
└── assets/                 light.css（@theme 浅色变量）、light_base.css、
                            light_components.css（CSS 组件类）、dark.css（暗黑覆盖）、style.css
```

归属判断顺序：跨页复用 → `component/`；只服务单个页面 → 就近放 `views/<模块>/`；后端数据结构 → `service/types/<域>.ts`；纯函数/格式化/轮询 → `helper/`；跨页共享状态 → `stores/`（先确认是否应聚合进 `portal`，见 1.2）。

### 0.2 常见任务 → 读哪几节 → 改完自检

| 任务 | 必读小节 | 改完自检 |
| --- | --- | --- |
| 新增一个资源列表页 | 1.4 类型命名、1.5 方法命名、1.6 页面容器与 toolbar、1.7 列表双视图与搜索、1.9 表格第一列、1.10 操作按钮色、1.17 CSS 类 | `npm run lint` + `python3 scripts/review-style.py` |
| 新增/修改后端接口调用 | 1.3 API 服务层、1.4 类型定义、1.5 方法命名、1.14 import 排序 | `npm run lint` + `npm run format:check` |
| 调整页面样式 / 新增组件 | 1.6–1.12（按场景）、1.16 暗黑模式、1.17 样式复用与新增组件审批（**先查复用方案，获批后方可新增组件**） | `python3 scripts/review-style.py` + `npm run build`；涉及新增组件须核对事前审批记录 |
| 表单、开关、多选类交互 | 1.11 表单与敏感字段（含 ToggleCard / Checkbox 规范） | `npm run lint` |
| 新增概览 Widget | 1.12 概览统计卡片 | `npm run build` |
| 改动 Explorer 或 SFTP | 1.18 强一致性规范（**两边必须同步改**） | `npm run lint` + 人工对照 1.18.5 清单 |
| 集中管理（center 模式）相关 | 1.2 状态管理的多节点约定、`helper/node.ts` | `npm run lint` |
| 新增/翻译前端文案 | 1.19 国际化（以中文为 key） | `npm run lint` |
| 新增模块目录或测试文件 | 0.1 目录归属、本节测试约定 | `npm test` |

---

## 1) 前端编码规范（Vue/Tailwind）

适用目录：`webview/src`

### 1.1 组件装饰器

使用 `vue-facing-decorator`（`@Component`、`@Prop`、`@Ref`、`@Watch` 等），类组件必须 `toNative()` 包装后导出。全局状态禁止再新增 `@Inject`/`@Provide` 方案，统一走 Pinia。

### 1.2 状态管理

- 全局状态使用 Pinia，入口为 `webview/src/stores/index.ts` 导出的 `usePortal()`
- `main.ts` 中创建 `createPinia()`，再初始化 `portal = usePortal()` 并注入路由守卫
- `portal` 聚合 `auth`、`system`、`ui`、`node` 等子 store；组件内统一 `portal = usePortal()`
- 多节点（中控模式）：当前节点由页面路径 `/n/<节点ID>/` 决定，切换是整页跳转（`helper/node.ts` 的 `switchNode`）；节点入口（头部切换器、侧边栏「集中管控」、`/node` 页面）只在 `portal.hasPerm('GET /api/node/nodes')` 为真时出现，页面挂载须等 `portal.initialized` 后判断，不满足时回到概览，不得在未启用时发起节点请求；「集中管控」是侧边栏二级折叠菜单（避免与 Swarm 的「节点」混淆），`/node` 重定向到 `/node/access`：「节点管理」是单个列表页，展示全部节点，以 pending/active/revoked 区分待接入、已激活和已吊销，接入 token 仅在创建时显示，桌面与移动端操作复用 `views/node/widget/node-actions.vue`；「端口转发」（`/node/portmaps`）把各节点规则展开成一张表，后端按节点整体替换规则，增删改一律经 `helper/portmap.ts` 的 `portmapPatch` 基于节点最新规则提交；节点管理与端口转发子页只依赖 `GET /api/node/nodes`，编辑按钮另按 `PUT /api/node/:id/portmap` 控制；侧边栏入口放在「用户管理」下方；头部切换器只负责切换节点，不放「集中管控」链接
- 权限：`permissionsLoaded`（布尔）、`permissions`（`string[]`，格式为 `"METHOD /api/path"`），通过 `portal.hasPerm(moduleOrRoute)` 检查；支持模块名（如 `docker`）和精确路由（如 `GET /api/docker/containers`）
- 仅中控视角显示的页面在路由 `meta.centerOnly` 声明，路由守卫、侧边栏和节点切换使用同一规则。
- 页面级草稿 store（如 `stores/config.ts`）不进 `portal`，由 `stores/index.ts` 直接导出 `useConfigStore()`：嵌套路由下由父布局统一 `load`/`save`，子页面仅绑定草稿，保存一次提交所有实际有改动的分区；登录会话变化时，`portal` 监听 `auth.sessionVersion` 并调用其 `reset()`

### 1.3 API 服务层

`service/api.ts` 单例 `class ApiService`，`export default new ApiService()`。请求统一通过 `http`/`httpBlob`（`service/client.ts`），前者类型安全已解包为 `APIResponse`，后者 Blob 下载专用；WebSocket 地址统一取 `wsUrl`

跨节点读请求由 `ApiService` 使用 `nodePath(nodeId)` 设置目标 `baseURL`。空节点 ID 表示中控或单机；未指定目标的接口使用当前页面视角。

### 1.4 类型定义与命名（强制）

`service/types/` 按域拆分（`docker`、`swarm`、`apisix`、`caddy`、`compose`、`cron`、`system`、`account`、`overview`、`filer`、`ssh`、`local`、`node`），`service/types.ts` 统一 `export *` 导出

| 场景 | 命名 | 示例 |
| --- | --- | --- |
| 列表/概览 | `XxxInfo` | `DockerContainerInfo`、`SwarmNodeInfo` |
| 详情/单条查询 | `XxxDetail` | `DockerImageDetail`、`SwarmNodeDetail` |
| 创建请求 | `XxxCreate` | `DockerContainerCreate`、`ApisixRouteCreate` |
| 更新请求 | `XxxUpdate` | `ApisixConsumerUpdate` |
| 复用创建类型 | `type XxxCreate = XxxSpec` | `ApisixUpstreamCreate = ApisixUpstream` |
| 响应结果 | `XxxResult` | `AuthLoginResult`、`ApiTokenResult` |
| 枚举联合 | `XxxType` / `XxxMode` | `ApisixUpstreamType`、`ComposeDeployTarget` |

禁止：`VO`/`BO`/`DTO` 等后缀

### 1.5 方法命名规范（强制）

`ApiService` 方法命名：`domainResourceAction` 驼峰格式

| 操作 | 命名模式 | 示例 |
| --- | --- | --- |
| 列表 | `domainResourceList(params?)` | `dockerContainerList()`、`apisixRouteList()`、`cronJobList()` |
| 单条 | `domainResourceInspect(id)` | `dockerImageInspect(id)`、`swarmNodeInspect(id)` |
| 创建/更新/删除 | `domainResourceCreate/Update/Delete` | `dockerContainerCreate(data)`、`dockerImageDelete(id)`、`cronJobCreate(data)` |
| 操作/动作 | `domainResourceAction(id, action)` | `dockerContainerAction(id, 'start')`、`cronJobRun(id)` |
| 状态切换 | `domainResourceStatus/StatusPatch(id, status)` | `apisixRouteStatus(id, 0)`、`cronJobStatusPatch(id, enabled)` |
| 统计/日志 | `domainResourceStats/Logs(id)` | `dockerContainerStats(id)`、`cronJobLogs(id)` |

- **域名前缀**：`docker`、`swarm`、`apisix`、`caddy`、`account`、`system`、`filer`、`compose`、`cron`、`local`、`node`、`ssh`
- **资源名**：单数形式
- **分组注释**：`// ==================== XXXX 相关 ====================`

### 1.6 页面容器、卡片与标题栏

- 列表/详情页最外层统一使用 `.page`，页面内部独立内容块才使用 `.card`
- 标题栏统一使用 `.page-toolbar`（定义于 `light_components.css`），固定在全局 header 下方；内嵌面板使用 `.page-toolbar-static` 取消吸顶
- 分组式页面（如系统配置）：分组切换入口统一放侧边栏折叠子菜单，页面内不重复提供目录/标签导航；账号安全、API 令牌等设置型页面复用系统配置的左对齐限宽单栏与表单分组样式
- 桌面与移动端结构相同时共用一套标题与操作标记，允许直接在 `.page-toolbar` 上使用 `flex items-center justify-between`。桌面显示按钮文字，移动端可用方形图标按钮，文字用 `max-md:sr-only` 保留可访问名称
- 仅在布局结构确实不同时独立渲染桌面 `.toolbar-desktop` 和移动 `.toolbar-mobile`（或 `block md:hidden` 外层加内部标题行），外层 `.page-toolbar` 不再加布局类；两端共享状态与动作
- 详情页右侧仅保留刷新等功能按钮，**不添加返回按钮**
- 嵌套路由页面（如 `/system/config/*`）：父布局负责 `.page`、`.page-toolbar`、权限/加载/失败态与保存动作，子页面只输出 `max-w-4xl` 表单片段，不得重复编写 `.page`/`.page-toolbar`；子页文件名与分组 id 一致

**toolbar 图标与标题（强制）**：

- 图标：使用 `.page-icon` 类（布局）+ 调用方内联背景色（如 `bg-blue-500`）（禁止手写 `w-9 h-9 rounded-lg flex ...`）
- 标题：`<h1 class="text-lg font-semibold text-slate-800 truncate">`（不得用 `h3`/`h2`/`text-base`）
- 副标题：`<p class="text-xs text-slate-500 truncate">`
- 移动端左侧容器：`flex items-center gap-3 min-w-0 flex-1`，图标加 `flex-shrink-0`，文字容器加 `min-w-0`
- 桌面端右侧按钮区：`flex items-center gap-2 flex-shrink-0`（刷新等功能按钮）
- 移动端右侧按钮区：`flex items-center gap-1 flex-shrink-0`
- 移动端 toolbar 内有多行内容（如标题行 + tab 行）时，行间距用 `mb-3`；移动端 tab 行用 `mt-3`
- 桌面端 toolbar 左侧标题区：`flex items-center gap-3`（图标 + 标题文字块）

**列表页顶部工具栏顺序**：桌面端从左到右按 **搜索 → 筛选 → 刷新 → 其他动作 → 新增动作** 排列。新增、创建、接入等主操作放在最右侧；节点更新、导入等其他动作放在刷新和新增动作之间。某类操作不存在或因权限隐藏时，直接省略，不改变其余操作的相对顺序。移动端搜索与筛选可单独成行，按钮区仍按 **刷新 → 其他动作 → 新增动作** 排列。

**图标样式（强制）**：

- 形状：`rounded-lg`（禁止 `rounded-full`/`rounded-2xl`）
- 尺寸：使用对应 CSS 类——`.empty-state-icon`（空状态/登录 64×64）、`.page-icon`（toolbar 36×36）、`.list-icon`（移动卡片 40×40）、`.row-icon`（桌面表格 32×32）、`.card-icon`（卡片标题 24×24）

### 1.7 列表双视图与搜索（强制）

- 桌面：`.card-table.card-table-desktop` + `<table class="data-table">`（表格直接贴边，无内边距，`overflow-x-auto` 由 `.card-table` 提供）
- 移动：`.card-list-mobile` + `.card-interactive` 卡片列表
- loading / 空 / 失败状态：统一使用 `<PageState>`（`component/page-state.vue`），禁止手写等价的 `.card-body` + `.empty-state` 结构。`loading` 显示加载动画；`failed` 显示警告图标，传入 `retry` 时附带重试按钮；其余场景传 `icon`、`title`、`description`，说明需自定义时用默认插槽；弹窗等已有内边距的容器加 `embedded`。布局或图标确有不同的场景可直接使用 `.empty-state`。视口高度不超过 `32rem` 时，主内容区自动缩小空状态的纵向留白
- 列表有数据时用 `<template v-else>` 包裹桌面和移动两个分支，**不得用 `<div v-else>`**（减少无意义 DOM 层级）

**标准列表页结构**：

```html
<!-- Loading -->
<PageState v-if="loading" loading />

<!-- 空状态 -->
<PageState v-else-if="list.length === 0" icon="fa-box" :title="$t('暂无数据')" :description="$t('点击「新建」开始创建')" />

<!-- 列表 -->
<template v-else>
  <div class="card-table card-table-desktop">
    <table class="data-table">...</table>
  </div>
  <div class="card-list-mobile">
    ...移动端卡片...
  </div>
</template>
```

- 所有资源列表页必须提供 `searchText` + `filteredXxx` 过滤逻辑，并使用 `webview/src/component/page-search.vue`，禁止手写重复的搜索框 HTML
- 页面级键盘输入直达搜索只能通过 `PageSearch` 的 `type-to-search` 启用；禁止页面直接调用 `bindTypeToSearchFocus`
- 每个列表页只允许一个 `PageSearch` 设置 `type-to-search`（通常为桌面搜索框）；移动端搜索框复用同一个 `search-key`，但不设置 `type-to-search`
- `search-key` 使用稳定唯一值（建议与路由名一致，如 `docker-images`、`apisix-routes`、`system-audit-logs`）
- 过滤逻辑保留在页面内，不下沉到 `PageSearch`；组件只负责输入 UI、`v-model` 和键盘直达绑定
- 需要单行呈现的多选筛选复用 `<OptionMultiSelect compact>`：触发器只显示默认提示、单项名称或选中数量，不铺开标签；搜索、勾选和清空在下拉面板内完成，键盘打开后聚焦搜索，`Escape` 关闭并恢复触发器焦点。桌面和移动端绑定同一筛选状态；选项标识与展示文字分开，用户名等业务数据不翻译

**移动端卡片顶部结构（强制）**：

```html
<div class="card-info-row">
  <div class="list-icon bg-xxx">
    <i class="fas fa-xxx text-white text-base"></i>
  </div>
  <div class="min-w-0">
    <span class="font-medium text-slate-800 text-sm truncate block">{{ 主名称 }}</span>
    <span class="text-xs text-slate-400 truncate block mt-0.5">{{ 副信息 }}</span>
  </div>
</div>
```

- 卡片图标：使用 `.list-icon` 类（40×40），禁止手写 `w-10 h-10 rounded-lg`
- 主名称：`font-medium text-slate-800 text-sm truncate block`
- 副信息：`text-xs text-slate-400 truncate block mt-0.5`

### 1.8 移动端卡片属性行对齐（强制）

卡片内每条属性行由 `<标签 span>` + `<值>` 组成，**行间距统一 `mb-3`**：

- 纯文本：`flex items-center gap-2 mb-3`，值用 `text-slate-500`
- badge/code：`flex items-start gap-2 mb-3`，标签加 `mt-0.5`
- badge 形状：`rounded-lg`（禁止 `rounded-full`/`rounded-md`）

```html
<!-- 纯文本 -->
<div class="flex items-center gap-2 mb-3">
  <span class="text-xs text-slate-400 flex-shrink-0">创建</span>
  <span class="text-xs text-slate-500">{{ value }}</span>
</div>

<!-- badge -->
<div class="flex items-start gap-2 mb-3">
  <span class="text-xs text-slate-400 flex-shrink-0 mt-0.5">状态</span>
  <span class="inline-flex items-center px-2 py-0.5 rounded-lg text-xs font-medium ...">{{ value }}</span>
</div>

<!-- code -->
<div class="flex items-start gap-2 mb-3">
  <span class="text-xs text-slate-400 flex-shrink-0 mt-0.5">路径</span>
  <code class="text-xs bg-slate-100 px-2 py-0.5 rounded-lg break-all">{{ value }}</code>
</div>
```

### 1.9 表格第一列布局（强制）

- `<td>` 设 `max-w-[280px]`（纯短 ID 列除外）
- 副信息（描述/host/ID）显示在主名称下方，不占独立列
- 外层 flex 加 `min-w-0`，图标 `flex-shrink-0`，文字容器 `min-w-0` + `truncate block`
- 副信息样式：`text-xs text-slate-400 truncate block mt-0.5`；等宽内容加 `font-mono`；空值加 `v-if`
- **主名称直接用 `<span class="font-medium text-slate-800 truncate block">`，不得用额外 flex 容器包裹**

**桌面端表格文字颜色规范**：

- 数据列：`text-sm text-slate-600`
- 副信息行：`text-xs text-slate-400`
- 操作按钮列：`flex justify-end items-center gap-1`
- badge 形状：`rounded-lg`（禁止 `rounded-full`/`rounded-md`）

```html
<td class="td-resource">
  <div class="inline-info">
    <div class="row-icon bg-xxx">
      <i class="fas fa-xxx text-white text-sm"></i>
    </div>
    <div class="min-w-0">
      <span class="font-medium text-slate-800 truncate block">{{ 主名称 }}</span>
      <span class="text-xs text-slate-400 truncate block mt-0.5">{{ 副信息 }}</span>
    </div>
  </div>
</td>
```

图标配色跟随资源页主色（图标背景通常用 `400` 色阶，toolbar 用 `500` 色阶）：Docker 容器 `emerald/slate`（按状态）、镜像 `blue`、网络 `purple`、数据卷 `amber`、仓库 `purple`；Swarm 节点 `blue`、服务 `emerald`、任务 `cyan`；APISIX 路由 `indigo`、上游 `emerald`、消费者 `violet`、SSL `cyan`、插件配置 `rose`、访问授权 `amber`；Caddy 路由 `indigo`、证书 `cyan`、全局配置 `violet`、原始配置 `slate`；Compose `amber`、Cron `amber/violet`、用户 `blue`、Filer `primary`、集中管控 `orange`（工具栏与弹窗确认按钮用 `btn-orange`）。新模块选未用色（`rose`/`cyan`/`lime` 等）

#### 1.9.1 状态文字颜色（强制）

**状态值优先用文字颜色区分，不用 badge**；仅枚举型分类字段（驱动、类型等）才用 badge。

| 状态值 | 颜色 | 示例 |
| --- | --- | --- |
| 正常/运行/就绪（running / ready / active / enabled） | `text-emerald-600 font-medium` | 容器 running、节点 ready/active |
| 异常/停止/下线（stopped / down / error） | `text-red-500 font-medium` | 节点 down |
| 警告/排空/暂停（drain / paused / warning） | `text-amber-600 font-medium` | 节点 drain |
| 其他/未知 | `text-slate-500` | — |

- 通配符或空值（如 host `*`）用 `text-slate-400`（无 `font-medium`）
- 有意义的 host/域名用 `text-teal-600 font-medium`
- 数值型强调（如运行中任务数）用 `text-emerald-600 font-medium`

#### 1.9.2 枚举 badge 配色

枚举型分类字段（驱动、协议、类型等）使用 badge，颜色跟随模块主色：

| 模块/字段 | badge 配色 |
| --- | --- |
| 网络驱动（docker network driver） | `bg-purple-50 text-purple-700` |
| 路由上游（apisix upstream） | `bg-indigo-50 text-indigo-700` |
| 其他枚举 | 跟随模块主色，`bg-{color}-50 text-{color}-700` |

#### 1.9.3 权限/角色图标颜色

| 角色/权限 | 图标 | 颜色 |
| --- | --- | --- |
| 创始人/超级管理员 | `fa-crown` | `text-violet-400` |
| 有自定义权限 | `fa-key` | `text-amber-400` |

### 1.10 操作按钮语义色

统一格式：使用 `.btn-icon-{color}` 语义类（如 `.btn-icon-slate`、`.btn-icon-blue`、`.btn-icon-emerald`）

| 操作 | 配色 | 图标 |
| --- | --- | --- |
| 创建/启动/激活 | `emerald` | `fa-plus` / `fa-play` |
| 编辑/重启 | `blue` | `fa-pen` / `fa-rotate` |
| 重命名（含可同时移动的单项入口）/批量移动 | `blue` | `fa-pen-to-square` / `fa-file-export` |
| 停止/排空/告警 | `amber` | `fa-stop` / `fa-arrow-down` |
| 删除/移除 | `red` | `fa-trash` / `fa-xmark` |
| 详情/日志/暂停 | `slate` | `fa-circle-info` / `fa-file-lines` / `fa-pause` |
| 统计/扩缩容 | `indigo` | `fa-chart-line` / `fa-up-right-and-down-left-from-center` |
| 终端 | `teal` | `fa-terminal` |
| 禁用/只读 | 行级按钮由原生 `disabled` 统一呈现灰色和禁用光标，不手写状态类 | — |

> 编辑按钮颜色跟随资源主色：APISIX 路由 `indigo`、消费者 `violet`、SSL `cyan`、上游 `emerald`、插件配置 `rose`；Caddy 路由 `indigo`、证书 `cyan`；其他模块通常使用 `blue`，但可按资源主色保持一致。

同一用户意图跨页面沿用同一图标；共用弹窗或接口但意图不同的动作不要强行统一。修改图标时在实际桌面操作列和移动端卡片中对照相邻按钮，确认在正常显示尺寸下能靠轮廓区分，不能只靠颜色或悬停提示；有明确对象的动作不要用通用箭头代替。

**移动端操作按钮区（强制）**：

- 容器：`flex flex-wrap gap-1.5 pt-2 border-t border-slate-100`（**`gap-1.5` 不得用 `gap-1`**）

### 1.11 表单与敏感字段

**间距规范（强制）**：

| 场景 | 类 |
| --- | --- |
| 表单字段间距 | `space-y-4` |
| 表单分组（section）间距 | `space-y-6`，或 `divide-y divide-slate-100` + 每组 `py-6`（首组 `pb-6`，末组 `pt-6`） |
| 表单内嵌子分组分隔线 | `<hr class="form-divider" />` 作为分组的同级元素，由同一个 `space-y-*` 或纵向 `gap-*` 控制线上下留白；分组标题 `mb-4` |
| 表单保存/操作按钮区 | `mt-6 pt-4 border-t border-slate-200` |
| 表单提交按钮与说明文字 | `flex items-center gap-3` 或 `flex flex-col sm:flex-row sm:items-center gap-3` |
| **card-body 内容区（详情/图表/通用内容）** | `card-body space-y-4` |
| **移动端卡片列表** | `card-list-mobile` |
| **card-body 日志/紧凑内容区** | `card-body space-y-3` |

> `space-y-6` 仅用于表单分组（section）间距，**禁止**用于 `card-body` 内容区（详情页等）。

- 页面级表单使用 `max-w-4xl` 左对齐限宽；分组之间用 `space-y-6`，组内字段用 `space-y-4`。弹窗宽度见 1.11.2
- 每个设置小节用 `.config-section-heading`、`.config-section-title` 和 `.config-section-description`，附简短说明。小节说明和表单帮助文案不加句末标点，各语言一致；句内标点和代码示例保持原样。标题准确反映配置范围，同一流程的表单、结果与安全提示放在同组；标题旁的状态徽章垂直居中，窄屏允许换行
- API 调用示例用占位地址与令牌，不代入真实凭据；优先演示无外部依赖的只读请求，注明所需权限；长命令在代码块内独立横向滚动
- 编辑器/双栏内容（如 Compose 部署的 yml + .env）不设限宽，占满 `card-body`
- CodeMirror 统一包裹在 `.panel-frame` 内，实际 `.cm-editor` 默认高度 `15rem`，内容区独立滚动；需要特殊高度时使用 `<Codemirror :style="{ height: '...' }">`，禁止在组件包装层用 `h-*` / `min-h-*` / `max-h-*`（包装层为 `display: contents`，高度不生效）。保留全页、预览和日志的专用尺寸；脚本示例放入编辑器 `placeholder`，不预填实际内容
- label 复用 `.form-label`，input 复用 `.input`，help 复用 `.form-help`（`text-xs text-slate-500 mt-1`）
- 字段标题仅保留名称、单位、必填标记和必要操作；可选、输入格式、留空行为及示例统一放到控件或控件组下方的 help，与已有注解合并去重，不在标题旁或括号内重复。保留独立业务警告、状态标记和可点击链接；共享组件的说明在组件内统一处理
- 密钥/密码：后端敏感字段 `json:"-"`，前端 `type="password" autocomplete="new-password"`，留空保存=不修改，placeholder："留空保持不变"

- **Toggle Switch 规范**（单一功能启用/禁用开关）：统一使用 `<ToggleCard>` 组件（`webview/src/component/toggle-card.vue`），禁止手写内联 Tailwind toggle 样式或直接使用底层 CSS 类：

  | Prop | 类型 | 说明 |
  | --- | --- | --- |
  | `v-model` | `boolean` | 开关状态 |
  | `label` | `string`（必填） | 开关标题 |
  | `desc` | `string` | 描述文字（可选，也可用 `#desc` slot 传入富文本） |
  | `violet` | `boolean` | 激活色为 violet（如 Caddy Global 场景） |
  | `disabled` | `boolean` | 禁用状态 |
  | `alwaysExpanded` | `boolean` | 始终显示 default slot 内容，默认 false；适用于开关仅控制业务启停、说明需常显的卡片 |

  功能开关标题统一使用文字，不添加装饰图标或彩色图标容器；必要的状态文字及加载转圈可保留。自定义标题沿用组件默认文字样式（`text-sm text-slate-600`），说明通过 `desc` / `#desc` 统一渲染。

  可选插槽：`#label` 自定义标题区（标题、状态及加载反馈，`label` 仍用于开关无障碍名称）；`#control` 替换右侧开关（如只读状态）；`#desc` 自定义说明；default slot 为开启后展开的内容。不传插槽时保留原有开关行为。

  ```html
  <!-- 无 body：普通 toggle 行 -->
  <ToggleCard v-model="field" label="开关文字" desc="描述说明（可选）" />

  <!-- 有 body：展开时变 card，收缩时仍是普通 toggle 行 -->
  <ToggleCard v-model="field" label="开关文字">
    <!-- 展开后显示的内容 -->
  </ToggleCard>

  <!-- desc 含 HTML 时用 #desc slot -->
  <ToggleCard v-model="field" label="开关文字">
    <template #desc>描述 <code>示例</code></template>
  </ToggleCard>
  ```

  使用场景：单个布尔型功能开关（如 WebSocket 代理、FastCGI、目录浏览、TLS 配置项等）；有子配置项时传入 default slot，展开后自动呈现 card 样式。

  **子配置项的统一写法**：开关开启后才出现的子选项（输入框、说明、下级开关）一律放进 default slot，**禁止**在开关后面再用兄弟节点 `v-if` 显示——两种写法的视觉与行为不一致（兄弟节点不在 card 内、没有统一缩进与分隔线）。default slot 内允许再放 `<ToggleCard>`（内层按普通开关行渲染）；展开式样式使用子选择器（`.toggle-expand-card > .toggle-row`），新增样式时不得改回后代选择器，否则会误伤内层开关。

- **Checkbox 规范**（多选列表 / 无描述的简单开关）：统一使用以下结构，`<label>` 包裹 checkbox + 文字，描述段落在 `<label>` 外同级；禁止使用独立 `id`/`for` 绑定方式，禁止使用 `accent-*` 或裸 `w-4 h-4` 类（权限多选列表除外）：

  ```html
  <!-- 无描述 -->
  <label class="check-label">
    <input v-model="field" type="checkbox" class="rounded border-slate-300 text-{color}-500 focus:ring-{color}-500" />
    <span class="text-sm text-slate-600">选项文字</span>
  </label>

  <!-- 有描述（描述与 label 同级，mt-1 无缩进） -->
  <div>
    <label class="check-label">
      <input v-model="field" type="checkbox" class="rounded border-slate-300 text-{color}-500 focus:ring-{color}-500" />
      <span class="text-sm text-slate-700">选项文字</span>
    </label>
    <p class="text-xs text-slate-400 mt-1">描述说明</p>
  </div>
  ```

  使用场景：多选列表（插件、权限矩阵）或无描述的简单开关。`{color}` 与页面/资源主色一致。

- 整行点选样式复用 `.select-list`、`.select-item`、`.select-item-primary` 和 `.select-item-corner`；原生 checkbox 放在整行 `<label>` 内，使用 `sr-only` 隐藏外观，保留禁用和键盘操作。`data-selected` 驱动选中外观，`:focus-within` 显示整行焦点，不依赖 `:has()`。可见的「全选」框与权限列表统一为 16×16；全选范围与被禁用选项的可选规则由调用方决定

#### 1.11.1 弹窗 footer 提示信息位（强制）

`BaseModal` footer 的提示信息位（`#footer-note`，`.modal-footer-note`）**仅用于非交互的说明**，如前置条件、填写规则、注意事项或操作前的风险说明（例如「此操作不可恢复」）。没有说明时不传该插槽。

- **提示必须带图标**：`BaseModal` 为每个 `#footer-note` 自动渲染语义图标。普通说明用默认的 `info`，注意事项用 `footer-note-tone="warning"`，不可恢复等高风险提示用 `footer-note-tone="danger"`。插槽只传文案，不手写图标或重复设置提示颜色。
- **不放操作**：禁止放按钮、可点击链接、重试、复制等操作。确认、取消等弹窗级操作使用现有 footer 操作区；重试、复制等上下文操作放在弹窗主体的对应内容旁。
- **不放结果或执行状态**：成功、失败、校验错误、执行进度、生成的数据等不得放在提示信息位，即使以纯文本展示也不例外。字段校验反馈放在对应字段旁，过程与结果放在弹窗主体，短暂反馈复用现有通知机制。请求失败仍按 1.14.1 统一提示，不重复弹通知。
- **评审时按内容用途检查**：如果内容告诉用户「操作执行得怎样」「执行后得到了什么」，或提供可触发的动作，就不属于说明；不得仅通过去掉图标、颜色或按钮样式来规避这条规则。

#### 1.11.2 弹窗尺寸与标题栏（强制）

- 确认、表单、预览和编辑器弹窗统一复用 `BaseModal`，外框使用 `.modal-card`：桌面宽度上限为 `max-w-3xl`（标准字号下 768px），窄屏占满两侧各 16px 留白之间的空间。不得按业务场景覆盖宽度
- 不在调用方覆写标题栏高度。标准字号下共享标题栏为 64px，标题区与右侧操作垂直居中；没有副标题时，主标题最多两行；有副标题时各占一行，溢出截断，完整文字保留在 `title` 属性中。长正文由内容区滚动，不挤压标题栏
- 刷新与关闭统一使用标题栏右侧的 `.btn-icon-sm`（32×32）和 `text-sm`（14px）图标，提供本地化提示与无障碍名称。需要刷新时使用 `show-refresh`、`refresh-loading` 和 `@refresh`，不在页面自造刷新按钮；只读刷新时显示转圈并防重，仍允许关闭。提交或执行中的关闭限制沿用组件及业务规则，不借刷新状态控制

### 1.12 概览 Widget 统计卡片（强制）

概览页各服务 widget（`overview/widget/*.vue`）统一使用 `.overview-stat-grid`：

- 大屏最多四列；统计项超过四个时自然换行，禁止为了单行展示使用 `lg:grid-cols-5` 及以上，避免卡片过窄、文字频繁截断
- 卡片统一使用 `.stat-card`
- 卡片内容保持横向布局：图标（`.page-icon` + 模块主色）在左，标签和值在右；文字容器使用 `min-w-0 flex-1`，长值按需 `truncate`
- 加载状态：`flex items-center justify-center py-10` + `spinner`
- 错误/不可用状态：`flex items-center gap-3 py-6 px-4 rounded-xl bg-slate-50`
- `available` 字段由后端返回，`load()` 必须完整赋值所有 `CaddyInfo`/`DockerInfo` 字段，不得遗漏
- 服务区底部的管理数量统计（Docker 紧凑模式、APISIX、Caddy）使用 `<dl class="resource-service-summary">`，移动端两列、宽屏四列，图标与标签在左、数值在右；不使用 `.stat-card`。其加载与错误状态保持紧凑，监控指标和图表仍按各自权限独立显示。

### 1.13 统一工具与轮询

通用函数按职责复用 `webview/src/helper/format.ts`、`file.ts`、`dom.ts`、`chart.ts`、`monitor.ts` 等细分模块；轮询间隔使用 `helper/format.ts` 的 `POLL_INTERVAL`，监控容量格式化使用 `helper/monitor.ts`，图表数据集构造使用 `helper/chart.ts`

### 1.14 import 分组排序

`<script>` 内 import 按以下顺序，组间空一行，组内字母升序：

1. 第三方库  2. `@/stores/...` / `@/stores`  3. `@/router`  4. `@/service/...`  5. `@/helper/...`  6. `@/component/...`  7. `@/views/...`  8. 其余 `@/`  9. 相对路径

同模块普通导入在前、`type` 导入在后紧邻。批量整理仅处理 Vue 首个 `<script>` 块，不处理普通 `.ts`；副作用导入保留原顺序。`cd webview && python3 scripts/sort-imports.py --check`（`--dry-run` 同义）有差异返回 1；`npm run format:check` 编排 Vue import、ESLint 和类型的只读检查，任一步失败都会非零退出；`npm run format` 会写入修复。

#### 1.14.1 控制流语句与请求错误（强制）

**控制流写法**

- `if` / `else if` / `else` / `for` / `while` / `do` / `try` / `catch` / `finally` 必须带 `{}`，不得省略花括号，也不得写成单行；`else`、`catch`、`finally` 与前一个 `}` 同行。
- 例外：整个函数（方法、getter、箭头函数）写在一行且只有一条语句时可保持单行，如 `get total() { return this.items.length }`；一行内用 `;` 串联多条语句不属于例外，必须展开。
- 例外：`catch` 后没有任何内容（包括注释）时，写成 `catch {}`，可放在同一行；有注释或语句时仍按多行展开。
- 模板（`<template>`）里的事件处理不得内联 `if` / `try` 等多行语句，抽成 `<script>` 里的方法再引用，如 `@update:model-value="onToggleMatchHeaders"`。

```ts
// ✅
if (!this.canList) {
    return
}
try {
    await api.xxx()
} finally {
    this.loading = false
}

// ❌
if (!this.canList) return
try { await api.xxx() } catch { /* ... */ }
```

**请求错误提示**

- 请求失败的提示由 `service/client.ts` 的响应拦截器统一弹出一次，页面 `catch` 中不得再重复调用 `showNotification('error', ...)`，也不要再展示 `error.message`。
- 新代码中，页面不需要做失败后的善后（关弹窗、重置状态等）时，直接 `await` 即可，不要为了吞错误而新增空 `catch {}`：已提示过的请求错误由 `main.ts` 的 `unhandledrejection` 与 `app.config.errorHandler` 兜底静默，其他错误（代码缺陷）照常抛出。
- 需要失败后善后时才保留 `catch`；只需恢复状态时用 `try/finally`。
- 存量代码中保留的空 `catch {}` 都是有意为之，不要批量删除。删除前必须确认：`try` 里是带拦截器的请求（不是 `JSON.parse` 等本地操作）；调用方没有 `await 之后依赖失败继续执行` 的逻辑，函数本身也没有靠返回 `false` 表示失败；`try` 之后若有收尾语句（如 `modalLoading = false`），改写为 `try/finally`，不能直接去掉。
- 前端本地校验、剪贴板、`JSON.parse` 等非请求类失败，仍需自行提示。
- 确认框的 `onConfirm` 抛错时，`stores/ui.ts` 的 `handleConfirm` 会在 `finally` 中关闭确认框。

### 1.15 终端能力

系统终端与容器终端统一走 `@/component/terminal`（`TerminalPanel` 组件 + `WsTerminal` / `TerminalAdapter`），禁止页面直接创建 Terminal/WebSocket 实例

### 1.16 暗黑模式样式（强制）

暗黑模式样式统一在 `webview/src/assets/dark.css` 中定义，**禁止在组件中使用 `dark:` 前缀**。

当前暗黑模式主要通过 `.dark` 下覆盖 Tailwind CSS 变量实现：`--color-slate-*`、`--color-primary-*`、`--color-blue-*` 等；浅色主题变量在 `webview/src/assets/light.css` 的 `@theme` 中定义。

**新增颜色时必须同步更新**：

1. 如新增主题色，先在 `light.css @theme` 中补齐浅色变量
2. 在 `dark.css .dark` 中补齐对应暗色变量
3. 半透明背景使用 `.translucent-surface`，抽屉与遮罩使用对应的导航或弹窗类，暗色通过 `dark.css` 中的变量覆盖。
4. CodeMirror 等第三方组件需要覆写时，将选择器限定在组件内部。

**终端/日志区域**使用 `.terminal-surface` 保持固定的深底浅字。

### 1.17 CSS 组件库规范（强制）

#### 样式复用与新增组件审批

- **先查复用**：新增或调整任何前端样式前，先查 `webview/src/component/` 中的现有组件及其变体、`webview/src/assets/light_components.css` 中的语义类和现有主题变量。有等价方案时必须复用，禁止另写等价 CSS、重复拼装 Tailwind 类或另建同用途组件。
- **优先组合或扩展现有样式**：断点、间距等有意保留的差异可用现有变体或工具类处理；确无等价类且会重复出现的固定样式应抽成语义类。动态颜色、进度、拖拽尺寸等运行时值可通过 `:style` 传入 CSS 变量，固定规则留在样式表。
- **新增组件须事前审批**：现有组件、变体和组合都无法满足需求时，先在需求或评审记录中说明使用场景、已核查的复用方案及其不足、拟新增组件及影响范围。无论是页面私有组件还是共享组件，都须取得项目维护者或其指定评审人的明确确认并留存记录，方可开始编码。待确认、未回复或未通过均不得实施，不得先实现再补审批。
- **提交评审时核对**：说明复用了哪些已有样式；涉及新增组件时附上事前审批记录。没有审批记录的新增组件不得合并。

#### 文件结构与类清单

`light_components.css` 包含 15 个模块，按功能分组。1–13 位于同一个 `@layer components` 内；登录入口与 AI 助手各自成段，层内规则、层外覆盖和关键帧放在一起：

**1. 页面布局与卡片**

| 类 | 用途 | 禁止手写 |
| --- | --- | --- |
| `.page` | 页面级全宽内容容器 | `min-w-0` |
| `.page-viewport` | 与 `.page` 搭配，工具栏下的直接子元素 `.card-body`、`.card-table`、`.card-list-mobile` 或 `LogOutput` 独立滚动，桌面表头吸顶 | — |
| `.page-toolbar` | 页面标题栏，吸附于全局 header 下方 | `sticky top-16 z-30 bg-slate-50/80 backdrop-blur-xl border-b border-slate-200/70 px-4 py-3` |
| `.page-toolbar-static` | 内嵌面板工具栏修饰类，取消吸顶并防止收缩 | `position: static; z-index: auto; flex-shrink: 0` |
| `.title-text` | 通用标题文字 | `text-lg font-semibold text-slate-800 truncate` |
| `.toolbar-desktop` / `.toolbar-mobile` | toolbar 桌面/移动外层 | `hidden md:flex items-center justify-between`、`flex md:hidden items-center justify-between` |
| `.title-group` / `.inline-info` | 图标与文本信息组；需要填满工具栏剩余空间时加 `flex-1` | `flex items-center gap-3 min-w-0`、`flex items-center gap-2 min-w-0` |
| `.action-group` / `.action-group-sm` | 操作按钮组；仅桌面端显示时加 `hidden md:flex` | `flex items-center gap-2 flex-shrink-0`、`flex items-center gap-1 flex-shrink-0` |
| `.card` | 页面内部内容卡片 | `rounded-xl shadow-soft border border-slate-200/60 overflow-hidden` |
| `.card-interactive` | 列表交互式卡片（悬停阴影） | `rounded-xl border border-slate-200 p-4 hover:shadow-sm` |
| `.card-header` | 小卡片标题栏（widget/模态框内部） | `px-4 py-3 border-b border-slate-100 flex items-center gap-2` |
| `.card-body` | 卡片内容区（表单/详情/loading/empty/移动端卡片列表），带内边距 | `p-4` |
| `.card-table` | 卡片表格区（桌面端表格），无内边距，表格直接贴边 | `overflow-x-auto` |
| `.card-actions` | 移动端卡片底部操作按钮栏 | `flex flex-wrap gap-1.5 pt-2 border-t border-slate-100` |
| `.card-info-row` | 移动端卡片主信息行（图标+文字） | `flex items-center gap-3 min-w-0 flex-1 mb-3` |
| `.panel-frame` | 轻量边框面板及代码编辑器外框 | `rounded-xl border border-slate-200 overflow-hidden` |
| `.item-title` / `.item-title-sm` / `.item-subtitle` / `.item-subtitle-mono` / `.prop-label-start` | 列表/表格主副标题与属性标签 | 对应常用标题、副标题、mono 副标题、起始属性标签样式 |
| `.card-prop-row` | 移动端卡片属性行（标签+纯文本值） | `flex items-center gap-2 mb-3` |
| `.card-prop-row-start` | 移动端卡片属性行（标签+badge/code，值换行对齐） | `flex items-start gap-2 mb-3` |
| `.detail-value` | 详情页属性值容器（灰色圆角背景块） | `px-3 py-2 bg-slate-50 rounded-lg` |
| `.detail-value-mono` | 详情页属性值容器（等宽字体，用于 ID/代码/路径） | `block px-3 py-2 bg-slate-50 rounded-lg text-xs font-mono text-slate-700 break-all` |
| `.code-chip` | 小号等宽代码片段 | `inline-block text-xs px-2 py-0.5 rounded-lg font-mono break-all` |
| `.section-title` | 详情页信息分组标题 | `text-sm font-semibold text-slate-700 mb-3 pb-2 border-b border-slate-200` |
| `.section-title-table` | 后面紧跟表格时（去掉 margin，横线充当表格顶边框） | `mb-0` |
| `.option-card` / `.option-card-inactive` / `.option-card-disabled` / `.option-card-icon` | 单选模式/来源选择卡片 | `text-left rounded-xl border p-3 transition-colors`、`w-8 h-8 rounded-lg flex items-center justify-center` |

**2. 图标容器**

| 类 | 尺寸 | 用途 | 禁止手写 |
| --- | --- | --- | --- |
| `.page-icon` | 36×36 | Toolbar 模块标识图标（布局） | `w-9 h-9 rounded-lg flex items-center justify-center flex-shrink-0` |
| `.row-icon` | 32×32 | 桌面表格行第一列图标 | `w-8 h-8 rounded-lg flex items-center justify-center flex-shrink-0` |
| `.list-icon` | 40×40 | 移动端卡片列表图标 | `w-10 h-10 rounded-lg flex items-center justify-center flex-shrink-0` |
| `.card-icon` | 24×24 | 卡片标题图标容器 | `w-6 h-6 rounded-md flex items-center justify-center` |
| `.empty-state-icon` | 64×64 | 空状态图标容器 | `w-16 h-16 rounded-lg bg-slate-100 flex items-center justify-center mb-4` |

**3. 加载与空状态**

| 类 | 用途 |
| --- | --- |
| `.empty-state` | 加载中 / 空状态块 `flex flex-col items-center justify-center py-20`；主内容区在矮窗口使用 `py-4` |
| `.overview-loading` / `.overview-unavailable` | 概览 Widget 加载与不可用状态 |
| `.empty-note` | 紧凑空内容提示 |
| `.spinner` | 加载动画基础样式 `animate-spin rounded-full border-4 border-slate-200 border-t-primary-500` |
| `.spinner-lg` / `.spinner-md` | 加载动画尺寸：`.spinner-lg` 为 `w-12 h-12 mb-3` + spinner 基础样式；`.spinner-md` 为 `w-8 h-8 mr-2` + spinner 基础样式 |

**4. 按钮**

| 类 | 用途 | 禁止手写 |
| --- | --- | --- |
| `.btn` | 基础按钮（inline-flex，键盘焦点、禁用处理） | — |
| `.btn-sm` | 32px 紧凑文字按钮，用于辅助操作，搭配 `.btn` + 颜色类 | `h-8 px-2.5 text-xs` |
| `.btn-square` | toolbar 中仅显示图标的 36×36 方形按钮，需与 `.btn` + 颜色类组合使用 | `w-9 h-9 !px-0` |
| `.btn-{color}` | 颜色变体（primary/blue/cyan/indigo/amber/emerald/danger/rose/purple/violet/orange/secondary） | — |
| `.btn-ghost` | 幽灵按钮（透明背景） | — |
| `.btn-icon` | 表格和卡片行级操作，搭配 `.btn-icon-{color}` | — |
| `.btn-icon-{color}` | 图标按钮语义色（primary/slate/blue/indigo/violet/cyan/teal/emerald/amber/rose/red） | 手写等价的文字色与悬停背景 |
| `.btn-icon-sm` | 小型图标按钮 32×32（关闭/刷新等非行操作）；复制等短暂成功反馈使用 `data-success` | 手写等价的尺寸和悬停样式，或混用 `.btn-icon-{color}` |
| `.tab-group` | Tab 切换按钮组容器（整体高度 36px） | `bg-slate-100 p-1 rounded-lg flex items-center gap-0.5` |
| `.tab-btn` | Tab 按钮（文字与图标居中，h-7） | `h-7 px-3 text-xs font-medium rounded-md transition-colors flex items-center justify-center gap-1.5` |
| `.tab-btn-active` | Tab 激活态（白底+阴影） | `bg-white shadow-sm` |
| `.tab-btn-inactive` | Tab 非激活态 | `text-slate-500 hover:text-slate-700` |
| `.btn-category` / `-active` / `-inactive` | 分类过滤标签按钮 | — |
| `.btn-panel-toggle` / `-active` / `-inactive` | 面板模式切换按钮 | — |
| `.btn-tag-remove` | 多选标签删除按钮（×） | — |
| `.btn-proto` / `-active` / `-inactive` | 协议/枚举选择按钮（如 不限/HTTP/HTTPS） | `px-3 py-2 rounded-lg text-sm font-medium border transition-colors` |
| `.btn-add-row` | 虚线添加行按钮（表格式编辑区底部） | `w-full flex items-center justify-center gap-2 py-3 rounded-lg border border-dashed ...` |

**5. 导航与菜单**

| 类 | 用途 |
| --- | --- |
| `.nav-link` | 侧边栏导航链接 |
| `.nav-link-active` | 侧边栏导航激活态 |
| `.breadcrumb-btn` | 面包屑路径按钮 |
| `.dropdown-panel` | 下拉面板外观及固定定位，组件按运行时视口计算偏移和尺寸 |
| `.dropdown-item` | 下拉菜单项（普通）；`<button disabled>` 时自动呈现禁用态（`slate-300`、`cursor-not-allowed`、无悬停高亮），禁止再手写 `!text-*` / `hover:!bg-*` 覆盖 |
| `.dropdown-item-active` | 下拉菜单项（当前选中），与 `.dropdown-item` 组合使用，禁止手写 `text-primary-600 bg-primary-50` |
| `.dropdown-item-danger` | 危险操作的悬停色，与 `.dropdown-item` 组合使用 |

**6. 表格**

| 类 | 用途 | 禁止手写 |
| --- | --- | --- |
| `.th` | th 单元格（左对齐） | `text-left px-4 py-3 text-xs font-semibold text-slate-600 uppercase tracking-wider` |
| `.th-sm` | th 单元格（紧凑型） | `text-left px-3 py-2 text-xs font-semibold text-slate-600 uppercase tracking-wider` |
| `.th-right` | th 单元格（右对齐，操作列） | `text-right px-4 py-3 text-xs font-semibold text-slate-600 uppercase tracking-wider` |

**7. 表单与筛选**

| 类 | 用途 | 禁止手写 |
| --- | --- | --- |
| `.config-section-heading` / `.config-section-title` / `.config-section-description` | 配置页分组的容器、标题与说明 | 对应色带容器和分组文字样式 |
| `.form-label` | 字段 label（灰色大写标题） | `block text-xs font-semibold text-slate-500 uppercase tracking-wider mb-1` |
| `.form-divider` | 表单分组间的 `<hr>`，上下留白由父容器管理 | 分组容器的 `border-t` 与单独的顶部内边距 |
| `.input` | 文本输入外观；原生单行输入和表单下拉默认使用 46px，多行 `textarea` 高度保持自适应 | `w-full px-4 py-2.5 bg-white border border-slate-200 rounded-xl placeholder:text-slate-400 text-slate-700 hover:border-slate-300` |
| `.form-control` | 自定义单行控件及并排操作的标准高度，由 `--form-control-height` 统一管理；多选和开关标题行只用该值作为最小高度 | `h-[46px]` |
| `.form-disclosure` | 表单分组的折叠标题按钮，使用标准表单高度 | 手写等价折叠按钮样式 |
| `input.input + .btn` | 原生输入框后紧跟的按钮等高处理 | 手写固定高度 |
| `select` | select 基础样式（自定义箭头、边框交互） | `bg-white border border-slate-200 text-slate-700 appearance-none truncate hover:border-slate-300` |
| `select.input` | select 表单尺寸（配合 `.input` 使用） | `pr-10 rounded-xl`，固定高度 46px |
| `.select-sm` | 小尺寸 select（toolbar 内使用，固定 `h-9`） | `h-9 px-3 pr-8 rounded-md text-xs` |
| `.select-search-header` | 下拉选择器粘性搜索头部 | `px-3 py-2 bg-slate-50 border-b border-slate-100 flex items-center gap-2 sticky top-0 z-10` |
| `.select-list` | 下拉选择器选项列表容器 | `px-2 py-1.5 grid grid-cols-1 gap-1.5 bg-white` |
| `.select-footer` | 下拉选择器底部工具栏 | `px-3 py-2 bg-slate-50 border-t border-slate-100 flex items-center justify-between` |
| `.page-search-input` | 页面搜索框的固定尺寸和焦点基础样式 | `h-9 pl-8 pr-3 text-xs border border-slate-200 rounded-lg` |
| `.mobile-search` | 移动端搜索栏容器（桌面端隐藏） | `md:hidden px-4 py-2 border-b border-slate-100` |
| `.check-label` | checkbox/radio label 包裹层 | `flex items-center gap-2 cursor-pointer select-none w-fit` |
| `.toggle-row` / `.toggle` / `.toggle-on` / `.toggle-violet` / `.toggle-thumb` | 功能启用/禁用开关底层样式（由 `<ToggleCard>` 组件封装，禁止直接使用） | — |
| `.toggle-expand-card` / `.toggle-expand-card-open` / `.toggle-expand-body` | 展开式 toggle card 底层样式（由 `<ToggleCard>` 传入 default slot 时自动使用，禁止直接使用） | — |

**8. 徽章与标签**

| 类 | 用途 | 禁止手写 |
|---|---|---|
| `.badge` / `.badge-sm` / `.badge-xs` / `.badge-primary` / `.badge-warning` / `.badge-success` / `.badge-muted` | 通用徽章 | `.badge`: `inline-flex items-center px-3 py-1 rounded-lg text-xs font-medium`; `.badge-sm`: `inline-flex items-center px-2 py-0.5 rounded-lg text-xs font-medium`; `.badge-xs`: `inline-flex items-center px-1.5 py-0.5 rounded-lg text-xs font-medium` |

**9. 监控与资源概览**

| 类 | 用途 | 禁止手写 |
| --- | --- | --- |
| `.stat-card` | 概览 Widget 统计卡片（规范 1.12） | `rounded-xl border border-slate-200 p-4 hover:shadow-md transition-shadow flex items-center gap-3` |
| `.resource-service-summary` | 服务底部紧凑管理统计；`dl` 内以 `div` 包裹 `dt` / `dd` | `grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-4` |
| `.metric-card` / `.monitor-chart-box` | 监控指标卡片与图表容器 | 对应卡片与图表容器样式 |
| `.monitor-card-header` / `.monitor-card-heading` / `.monitor-card-icon` / `.monitor-card-title` | 监控卡片头部：图标、标题与副标题区 | 对应头部布局、图标块与标题样式 |
| `.monitor-card-metrics` / `.monitor-headline` / `.monitor-card-value` / `.monitor-metrics-row` | 卡片右上角主指标（仅一个实时或汇总值，不带色块）与附加指标行 | 对应右对齐指标栈、标签加大号数值样式 |
| `.monitor-card-legend` / `.monitor-series` / `.monitor-series-dot` | 图表下方居中图例：色块 + 名称 + 当前值（可含累计值） | 对应图例容器、图例项与色点样式 |

**10. 终端与日志**

| 类 | 用途 | 禁止手写 |
|---|---|---|
| `.terminal-pane` | 终端黑色面板（固定深色背景，不跟随主题切换） | `flex-1 p-2 md:p-3 overflow-hidden`，背景 `#0f172a` |
| `.terminal-surface` | 终端、日志或预览使用的固定深底浅字 | 背景 `#0f172a`，文字 `#f1f5f9` |
| `.log-output` | 日志与文本预览布局；`LogOutput` 组件实时追尾时仅滚动该面板 | `p-3 text-xs font-mono leading-relaxed whitespace-pre-wrap break-all` |

**11. 弹窗与全局通知**

| 类 | 用途 | 禁止手写 |
| --- | --- | --- |
| `.modal-card` | 统一宽度与纵向布局的模态框卡片容器 | `w-full max-w-3xl flex flex-col overflow-hidden bg-white rounded-xl shadow-2xl border border-slate-200` |
| `.notification` | 全局通知，由 `NotificationManager` 按 `data-type` 配置成功或错误配色，复用主题卡片表面 | — |

**12–15. 专用模块**

| 模块 | 范围 |
| --- | --- |
| 12. 编辑器与 Compose | `.editor-page` 内的编辑区、`.editor-file`、`.compose-*` |
| 13. 启动页与工作台 | `.app-*` |
| 14. 登录入口 | `.login-*` 及其关键帧 |
| 15. AI 助手 | `.copilot-*`；覆盖第三方样式的规则须保留在组件层外 |

#### 使用规则

- **toolbar 图标与标题**：使用 `.page-icon`（布局）+ 调用方内联背景色，禁止手写等价 inline Tailwind
- **toolbar 下拉框**：使用 `.select-sm`（固定 `h-9`），禁止手写等价的 inline Tailwind
- **toolbar 操作按钮**：使用 `.btn-icon-{color}` 语义类，禁止手写 `text-{color}-600 hover:bg-{color}-50`
- **移动端搜索**：使用 `.mobile-search` 类，禁止手写 `md:hidden px-4 py-2 border-b ...`
- **表格骨架**：使用 `.data-table`、`.data-table-heading`、`.data-table-body`、`.data-table-row`，默认资源信息列用 `.td-resource`；表头单元格仍用 `.th` / `.th-sm` / `.th-right`。仅桌面显示的表格外层用 `.card-table.card-table-desktop`，对应移动端卡片列表用 `.card-list-mobile`。
- **标题与空状态**：副标题用 `.title-subtitle`，需单行截断时用 `.title-subtitle-truncate`；空状态用 `.empty-state-title` / `.empty-state-description`。移动卡片属性用 `.prop-label`，与换行值顶部对齐时用 `.prop-label-start`。
- **双列表单**：使用 `.form-grid` 配 `.form-grid-sm` 或 `.form-grid-md`；紧凑场景允许 `gap-3`。分组选项用 `.select-group` / `.select-item`，默认主色选中效果用 `.select-item-primary`；列表框选项用 `aria-selected`，原生 checkbox 行用 `data-selected`（见 1.11）。
- **卡片操作栏（移动端）**：使用 `.card-actions`，`gap-1.5` 不得用 `gap-1`
- **单选模式/来源卡片**：使用 `.option-card` + `.option-card-inactive` / `.option-card-disabled` + `.option-card-icon`
- **Tab 切换**：使用 `.tab-group` + `.tab-btn`，整体高度 36px
- **协议/枚举选择按钮**：使用 `.btn-proto` + `.btn-proto-active` / `.btn-proto-inactive`
- **虚线添加行按钮**：使用 `.btn-add-row`（表格式编辑区底部）
- **概览统计卡片**：使用 `.stat-card`（规范 1.12）
- **独立详情页 toolbar**：使用 `<DetailToolbar>`（`component/detail-toolbar.vue`），图标与标题居左，操作控件居右，保持无返回按钮；传入 `refresh` 时显示刷新按钮，页签放 `tabs` 插槽，其余操作放 `actions` 插槽（插槽参数 `mobile` 区分两端）。同一资源的多个详情页用 `<ResourceTabs>`（`component/resource-tabs.vue`）切换，页签在该组件内按资源登记
- **header 区域文字按钮统一**：`app.vue` header 中的文字按钮（如工具箱链接、AI 助手）统一使用 `btn btn-ghost px-4 py-2 text-sm gap-2`，禁止个别按钮手写冗余 inline class
- **`.section-title` 强制规范**：
  - 文字颜色 `text-slate-700`、字号 `text-sm`、加底部边框 `border-b border-slate-200 pb-2`
  - 后面紧跟表格时，追加 `section-title-table` 类（去掉 margin，横线直接紧贴表格）
  - 禁止手写 `text-xs ... text-slate-500` 等过时写法

#### 禁止

- 在有对应 CSS 类的情况下使用等价的 inline Tailwind 类
- 在组件中使用 `dark:` 前缀（暗黑模式样式统一在 `dark.css`）
- `.btn-icon-sm` 用于表格/移动卡片行级操作（应使用 `.btn-icon-{color}`）
- `.section-title` 后紧跟表格时，手写 `border-b` 或 `mb-3`（应使用 `.section-title-table`）

#### 样式自检脚本

`webview/scripts/review-style.py` 是本文件样式规范的辅助检查脚本：扫描 `webview/src/**/*.vue`，并校验路由中显式引用的 Vue 页面文件；`ERROR` 会返回非零，`WARN` 需要人工处理。脚本会对 `#footer-note` 内可识别的交互控件给出警告，并拒绝手写图标；提示文案是否属于结果或执行状态、是否已有可复用样式、是否有事前审批记录，均须由评审人核对。新增 CSS 组件类或强制规范时需同步更新该脚本。

---

## 1.18 Explorer 与 SFTP 强一致性规范

Explorer（文件管理器）与 SFTP（SSH 文件传输）是两个功能相似的文件管理模块，**必须保持强一致性**，包括样式、交互、逻辑三个层面。

### 1.18.1 组件结构一致性

| 要求 | 说明 |
| --- | --- |
| 模态框组件 | 必须使用 `BaseModal` 组件，通过 `expose: ['show']` 暴露方法 |
| 模态框引用 | 必须使用 `ref="modalRef"`，并通过 `@Ref` 获取引用 |
| 模态框状态 | 使用局部 `loading` 状态（非全局 `portal` 状态），通过 `:loading="loading"` 绑定 |
| 成功回调 | 通过 `this.$emit('success')` 通知父组件刷新，而非直接调用全局方法 |

### 1.18.2 样式一致性

| 要求 | 说明 |
| --- | --- |
| 按钮配色 | 必须遵循 **1.10 操作按钮语义色**规范，且两个模块配色完全一致 |
| 图标使用 | 相同功能的按钮必须使用相同的图标（如权限都用 `fa-key`） |
| CSS 类 | 使用相同的 CSS 类（如 `btn-icon-slate`、`input`、`form-label` 等） |
| 布局结构 | 模态框内部布局、表单结构、提示信息样式必须一致 |

### 1.18.3 交互一致性

| 要求 | 说明 |
| --- | --- |
| 按钮文本 | 确认、提交按钮及弹窗标题在等待期间保留原文案，只用转圈、`aria-busy` 和禁用状态反馈，并同步防重；适用于桌面、移动端和共享组件 |
| 禁用逻辑 | 相同场景的禁用逻辑一致（如 `:disabled="!formData.newName.trim()"`） |
| 通知提示 | 成功/失败通知格式一致（如 `"文件保存成功"`、`"权限修改失败: " + error`） |
| 路径处理 | 文件路径构建逻辑一致（都使用 `basePath + '/' + file.name` 格式） |

### 1.18.4 配色对照表

| 操作 | 配色 | Explorer | SFTP |
| --- | --- | --- | --- |
| 编辑/重命名 | `blue` | `btn-icon-blue` | `btn-icon-blue` |
| 权限查看 | `slate` | `btn-icon-slate` | `btn-icon-slate` |
| 删除 | `red` | `btn-icon-red` | `btn-icon-red` |
| 下载/预览/进入 | `slate` | `btn-icon-slate` | `btn-icon-slate` |
| 压缩/解压 | `amber` | `btn-icon-amber` | - |
| 上传 | `teal` | - | `btn-icon-teal` |

### 1.18.5 检查清单

在修改 Explorer 或 SFTP 相关代码时，必须检查：

- [ ] 模态框组件结构是否与对方一致（`BaseModal`、`expose`、`ref`）
- [ ] 按钮配色是否与对方一致（参考 1.18.4 配色对照表）
- [ ] 图标是否与对方一致（相同功能用相同图标）
- [ ] 表单样式是否与对方一致（相同的 CSS 类）
- [ ] 确认、提交按钮和标题的文案是否稳定，转圈、忙碌与防重状态是否一致
- [ ] 成功/失败通知格式是否一致
- [ ] 路径构建逻辑是否一致

**违反强一致性的代码将被视为不规范，需要在合并前修复。**

---

## 1.19 国际化（以中文为 key）

- 中文（简体，`zh-Hans`）是源语言，也是文案的 key：模板与代码里直接写中文，各语言译文登记在 `locales/messages/<code>.ts`（中文原文 → 译文）
- **新增语言只需新建 `locales/messages/<code>.ts`**，默认导出 `LanguageModule`（`code` / `label` / `short` / `htmlLang` / `tags` / `messages`）：`locales/index.ts` 用 `import.meta.glob` 自动发现，保留文件末尾的 `const language: LanguageModule = ...` 声明，构建时提取语言元信息，词典正文按需加载。切换入口、`Accept-Language`、`?lang=`、浏览器语言匹配都随之生效，不需要改其他代码；后端同时要新建 `server/i18n/lang_<code>.go`（见根 `AGENTS.md`）
- 语言代码用 BCP 47（`zh-Hant`、`en`、`ja`），前端直接把它作为 `Accept-Language` / `?lang=` 的取值，后端按同一套标签解析
- 首次访问按浏览器语言选择（`matchLocale`，逐级去掉末尾子标签匹配），用户主动切换后才写入 localStorage（`app-locale`）并从此固定
- 前端检查、导入、繁体生成和依赖均在 `webview/scripts/`，不导入或调用根目录后端工具，不提供 `--go` / `--target` 跨端参数；`locales/messages/zh-Hant.ts` 由 `webview/scripts/gen-zh-hant.py` 生成，不要手工编辑，术语与上下文规则维护在本地 `locale_utils.py` 的 TERMS / RULES；在 `webview` 目录创建并激活虚拟环境（`python3 -m venv .venv`、`source .venv/bin/activate`），执行 `python3 -m pip install -r scripts/requirements.txt`；前端生成和校验不需要 Go / `gofmt`，改前端规则或英文词典后执行 `npm run locales:gen`
- 根目录 `scripts/check-locale-contract.py` 是独立的只读跨端基础语义门禁，核对两端辅助模块的空白、JSON 解码、导入协议及基础报告，不读取业务词典、不约束本端术语和语言例外，也不是前端工具的运行依赖
- `locales/messages/ja.ts` 词条基本完整，缺失的回落中文原文（覆盖率以 `npm run locales:check` 为准）
- 补全译文：先 `npm --silent run locales:worklist -- ja > /tmp/ja.jsonl` 导出未译清单（每行 `{"key","en"}`），填入 `key` 与 `translation`（缺少该字段时兼容旧 `ja`；显式空白值跳过且不回退，非法类型或换行报错）后通过 `npm run locales:apply -- --lang ja --file /tmp/ja.jsonl` 导入前端词典；`npm run locales:check` 报告各语言覆盖与多余/空值/占位符不一致的词条，不会自动改文件；空白语义与 ECMAScript 一致（含 `U+FEFF`），打印的导出、安装依赖及重新生成命令使用当前解释器和绝对路径，不依赖工作目录
- 模板与类组件方法用 `$t('中文原文')`（`this.$t`），`.ts` 里用 `useLocaleStore().t('中文原文')`；未登记译文时回落中文原文，不会出现空白或 key 泄漏
- 语言状态在 `stores/locale.ts`（`locale` / `meta` / `locales` / `t` / `setLocale`）；组件经 `usePortal()` 读取 `locale` / `localeMeta` / `locales` 并调用 `setLocale`
- 类组件的字段初始化器在构造函数中执行，此时实例上还没有 `$t`：字段里只保留中文字面量，在渲染处（模板 `$t(x.label)` 或方法内 `this.$t(x)`）再翻译；需要翻译的派生值用 getter
- 切换入口：`component/locale-switch.vue`（下拉，登录页与 `header` 认证模式使用）与 `user-menu.vue` 内平铺的语言列表，语言列表都来自 `portal.locales`；切换后写 localStorage 并同步 `<html lang>`
- 请求语言由 `service/client.ts` 的 `Accept-Language` 头带给后端，后端按同一语言返回提示文案（见根 `AGENTS.md` 的 i18n 小节）
- 新增可翻译文案：保持中文原文书写，只在 `locales/messages/en.ts` 补一条译文；繁體由生成脚本补齐，其他语言按需补；不要引入语义化的英文 key，也不要为同一含义重复造词
- 不翻译：代码注释、`console`/`throw` 的内部异常、Webhook 模板等数据、状态与枚举的比较值、用户数据（文件名/容器名/镜像名）、发给 LLM 的提示词与工具说明（`helper/copilot/instructions.ts`、`chat.vue` 的 tool description）；工具执行失败等展示给用户的提示仍需翻译

---

## 2) 前端质量门禁

```bash
npm run lint                             # 类型检查 + ESLint
npm test                                 # Vitest 回归测试，用例位于 tests/，只读
npm run test:coverage                    # 按需生成覆盖率摘要
npm run format:check                     # Vue import / ESLint / 类型只读检查，失败非零退出
python3 scripts/check-api-contract.py        # 前端 API 方法与路由契约核对
python3 scripts/check-locales.py --strict     # 前端多语言词典与占位符核对
python3 scripts/gen-zh-hant.py --check         # 繁体生成物只读校验
python3 scripts/review-style.py          # 前端样式一致性辅助检查
npm run build                            # Vite 生产构建
```

CI 执行 `npm run format:check` 和 `npm test`。行为测试按 `src/` 目录结构放在 `tests/`，共享夹具放在 `tests/support/`；使用 jsdom，不依赖开发服务器或真实 API。组件测试按需挂载与卸载，不能替代桌面和移动端的真实浏览器验证。覆盖率摘要可用 `npm run test:coverage` 单独查看。

提交前另需人工确认：新增的 `if` / `for` / `while` / `try` / `catch` / `finally` 符合 1.14.1（带 `{}`、不单行），页面 `catch` 中没有重复的请求失败提示。

`npm run format` 会直接修复 Vue import / ESLint，调用 `format.py` 再调用本地 Node 工具及 `sort-imports.py`；任一步失败非零退出。`format.py --check` 只选择类型检查，不能代替 `--dry-run` 的完整格式只读检查；`--check --eslint` 可组合，`--all` 不与选择参数混用；`--parallel` 只并行只读任务，修复仍按顺序执行。`review-style.py` 只有 ERROR 阻断，WARN 需人工确认，并核对静态路由组件文件存在性。`fix-vue-tags.py` 仅为手工模板排版工具，先用 `--check` / `--dry-run` 预览，再显式运行修复；它不属于自动格式化链。完整脚本清单和两端依赖边界见根 `AGENTS.md` 第 10 节。
