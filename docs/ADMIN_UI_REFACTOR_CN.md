# S5M Admin UI 重构基线

目标仓库：`Tony855/S5M-Master`

## 重构原则

1. 先建立统一设计变量，再逐页调整组件；不通过不断追加 CSS 覆盖来修复布局。
2. 保持 Vue 页面业务逻辑、API 契约、权限和操作语义不变；视觉重构不得改变功能行为。
3. 桌面端优先保证信息密度和操作效率，移动端优先保证可读性、触控空间和正常纵向滚动。
4. 在线、离线、异常、待确认、未知状态使用一致且语义明确的颜色，不以颜色作为唯一状态表达。
5. 所有交互控件保留键盘焦点提示，并尊重 `prefers-reduced-motion`。
6. 长机器码、域名、YAML、日志和错误信息必须允许换行或在明确容器内横向滚动，不得撑破页面。

## 当前基线

- 主题变量统一在 `server/web/app.css` 顶部的唯一 `:root` 区块维护。
- 全局焦点可见性和减少动态效果规则已建立。
- 页面结构仍由 `server/web/index.html` 管理，交互逻辑仍由 `server/web/app.js` 管理。
- 当前 CSS 历史规则仍有重复选择器和重复媒体查询；本轮先建立可验证基线，后续按页面分批合并，不做一次性全文件格式化或无差别删规则。

## 分阶段执行

1. 统一基础设计 token、焦点状态和动态效果策略。
2. 整理应用外壳：侧栏、移动导航、顶部栏、主内容滚动容器。
3. 整理概览：指标卡、节点状态表、移动端节点卡片。
4. 整理代理管理：筛选、分组、批量工具栏、桌面表格和移动卡片。
5. 整理实例管理：身份信息、健康状态、运行环境、诊断详情和操作区。
6. 整理配置管理：节点 Mihomo YAML、DNS 配置和订阅配置的导航与编辑布局。
7. 整理系统运维：日志、备份、内核和维护操作。
8. 执行桌面、平板、手机视口检查及交互回归。

## 验收门槛

- 静态 UI 样式契约测试通过。
- 前端资源引用和构建/打包检查通过。
- 页面无非预期横向溢出；表格横向滚动只发生在自身容器。
- 所有按钮、弹窗、表单、菜单和批量操作保持原有行为。
- 状态展示不将未知误报为在线或健康。
- 不能以静态测试代替浏览器视觉验收；没有真实浏览器检查证据时，不宣称完成视觉验收。


## 用户确认的管理员后台预览方案与跟进状态（2026-12-27）

### 已确认的导航与视觉方向

用户已确认采用模板 A，保留六个独立入口，导航顺序固定为：

1. 系统概览
2. 节点设备管理
3. 代理管理
4. 配置管理
5. Mihomo 模板
6. 系统运维

- 不合并“配置管理”和“Mihomo 模板”；模板继续作为独立工作区。
- 保留四套主题：经典浅色（默认）、深色专业、柔和灰白、蓝色科技。
- 统一线性图标、统计卡片、状态标签、表格、表单、弹窗与按钮的视觉规范。
- 桌面端优先信息密度和操作效率；移动端采用适配的卡片与触控布局，不简单缩小桌面表格。
- 只重组和展示现有数据与既有操作，不借视觉重构增加新 API、新业务功能或改变权限/操作语义。
- 保留现有 Vue 3、Element Plus、页面数据加载和 WebSocket 实时通道；视觉调整不得改动 WebSocket 生命周期、心跳、重连和断线恢复行为。
- 设备来源 IP/CIDR 配置仍归属于节点设备；代理只定义出口。
- 所有预览示例数据仅用于展示，不代表真实设备、服务器或实时统计数据。

### 代码审查基线

- 已审阅 `server/web/index.html`、`server/web/app.js`、`server/web/admin-theme.css`、`server/web/app.css`，确认现有前端为 Vue 3 + Element Plus，并已有六个管理页面、四套主题及桌面/移动端布局基础。
- 现有页面已有各自的数据和操作流程；后续只能在现有流程上调整布局，不得把预览原型误当作已实现的页面。
- CSS 中存在重复选择器和重复媒体查询的历史规则；后续应按组件/页面分批整理，避免追加覆盖规则或一次性重写整个样式文件。
- 管理后台加载性能仍需以实际代码调用链、资源加载、页面初始化、按需请求、重复渲染及 WebSocket 生命周期为依据单独验收；本次视觉预览不构成性能修复证据。

### 当前进度与下一步

- [x] 现有前端页面、样式入口与交互代码完成初步审阅。
- [x] 六个独立导航入口及顺序确认。
- [x] 四套主题和桌面/移动端方向确认。
- [x] 六页面交互预览已提供并获用户确认。
- [x] 完成首轮页面初始化、数据请求、组件渲染和 WebSocket 生命周期只读性能调用链核查；实测性能基线与按依赖排序的最终批处理清单仍待完成。
- [ ] 等待用户明确授权后，才可修改仓库中的 HTML/CSS/JS；未经授权不得提交代码、创建 PR 或部署。
- [ ] 获得授权后按批次统一实现，并运行静态 UI 契约、JS 语法、构建/打包及相关 CI。
- [ ] 在真实浏览器完成桌面、平板、手机视口与交互回归；未完成前不得宣称视觉验收通过。

**状态：设计预览已确认；仓库代码实现尚未开始。** 本记录只更新设计决策和跟进状态，不代表任何前端代码已经修改。


## 管理后台首轮性能与实时通道架构审计（只读，2026-12-27）

### 已核对的调用链

- 浏览器静态资源：HTML 引入 Element Plus、`app.css`、`admin-theme.css`；Vue、Element Plus、图标库和 `app.js` 使用 defer 脚本加载。当前尚无浏览器网络瀑布图，不能判断静态资源是否为主要耗时。
- 首屏初始化：登录态恢复后，`onMounted` 启动实时通道连接和 5 秒一次的心跳过期检查；浏览器先通过 HTTP 获取一次性 ticket，再建立 WebSocket。当前页面快照在 WebSocket `onopen` 后才触发，因此 ticket/握手时间会直接进入首屏数据等待时间。
- 页面数据：按当前页面加载快照；重连后也只同步活动页面需要的数据。设备列表初次最多渲染 30 条，代理模式通过单次批量接口读取；模板页面先取模板列表，再并发取选中模板详情、版本和节点状态。
- 并发与一致性：概览、设备列表和代理列表均有请求合并/队列标记；设备数据有 binding/status revision 防止旧快照覆盖较新的实时事件；设备配置、模板和来源地址池使用 generation 防止过期请求回写。
- 实时事件：前端使用 request_id 关联 WebSocket RPC；断线时立即拒绝待处理请求，重连采用 1 秒起、上限 30 秒的指数退避及随机抖动，稳定连接 30 秒后重置退避。
- 服务端 WebSocket：连接级 RPC 队列容量 8；只读 RPC 可并发执行，每连接最多 4 个只读 RPC，并受全局 32 个 RPC slot 限制；写操作等待先前只读请求完成并作为顺序屏障。Ping 间隔 25 秒，Pong 后刷新 90 秒读超时；慢 RPC 记录超过 2 秒的耗时与队列深度；单个 RPC 超时 30 秒。
- 服务端已有异步 RPC 与数据库阻塞期间 Ping/Pong 的专项测试；现有测试覆盖慢 RPC 不阻塞读循环、写操作顺序边界、断开取消及数据库连接池等待等场景。静态检查未发现应通过视觉重排改变 WebSocket 生命周期的理由。

### 初步风险与优化候选（尚未认定为缺陷）

1. **首屏等待链路**：ticket 请求 + WebSocket 握手 + 首屏 RPC 构成串行等待。下一步需分别测量 ticket、握手、首个 RPC、Vue 首次渲染耗时；不得直接引入 HTTP 轮询作为替代。
2. **高频状态事件 CPU**：每个状态事件对 Agent 列表和概览节点数组执行线性查找；5 秒定时器扫描心跳状态。应在不同设备数量下测量事件频率、主线程耗时和渲染耗时，再决定是否需要索引缓存/批量更新。
3. **页面切换与快照请求**：页面切换和重连会触发对应数据刷新，现有队列能合并同时发生的请求，但尚未测量短时间来回切换时的请求次数、服务端队列等待和数据库查询耗时。
4. **CSS 级联维护成本**：`app.css` 和 `admin-theme.css` 有多处重复选择器及重复媒体查询（例如 app.css 的 `.instance-row`、760px 媒体查询；主题文件的 `.group-tab`、`.agent-detail-sections`）。重复不等同于可删除；需要逐页计算最终覆盖关系后再合并。
5. **实际首屏性能未知**：目前只有源码结构审阅，没有真实浏览器 Performance trace、网络瀑布图、CPU profile 或大规模设备数据测试。不得给出虚构的加载毫秒数或宣称性能问题已解决。

### 本批结论与剩余工作

- [x] 前端初始化、页面按需加载、请求合并和 generation 防旧数据回写的静态调用链审阅。
- [x] WebSocket ticket/握手、心跳、Ping/Pong、重连退避、RPC 队列与超时策略审阅。
- [x] 服务端异步 RPC worker 和现有阻塞/顺序测试覆盖范围审阅。
- [x] 两份 CSS 重复选择器与媒体查询的初步盘点。
- [ ] 真实浏览器采集首屏分段耗时和网络瀑布图。
- [ ] 使用代表性设备数量测试高频状态事件、Vue 更新和列表渲染负载。
- [ ] 按最终层叠结果形成 CSS 去重/合并顺序表。
- [ ] 形成不改变业务/API/WebSocket 行为的批量实现计划；等待用户明确授权后才修改 HTML/CSS/JS。
- [ ] 代码实现后的静态契约、构建、CI 和桌面/平板/手机浏览器验收。

**状态：首轮静态性能架构审阅完成；实测性能基线、代码优化和视觉回归尚未完成。没有修改任何前端或后端业务代码。**


## 第二轮集中核查：CSS 级联风险与验收基线（2026-12-27）

### CSS 静态盘点

- `server/web/app.css` 中重复定义较集中的选择器：`.instance-row`（8 处）、`.aside`（7 处）、`.main`（7 处）、`.card-panel`（6 处）、`.top-bar`（5 处）；还包括 `.grid-cards`、`.instance-list`、`.docker-controls` 等。
- `server/web/admin-theme.css` 中重复较集中的选择器包括 `.aside`、`.main`、`.top-bar`、`.group-tab`、`.instance-row`、`.instance-actions` 和 `.agent-detail-sections`。
- 上述为同名选择器的静态粗筛结果，不等于所有规则都冗余：其中包含主题覆盖、组件状态、断点差异和后置兼容修正。不得按重复次数直接删除。
- 后续整理必须按“基础 token → 全局壳层 → 页面组件 → 主题覆盖 → 断点覆盖”的顺序建立 selector/source-order 表；逐项记录属性覆盖、媒体查询范围和四套主题影响，再集中合并。

### 已有自动化前端验收覆盖

- `scripts/tests/admin-ui-style-contract.test.py` 已覆盖主题 token 唯一来源、焦点可见性、减少动态效果、HTML 资源引用、导航可访问性、移动导航、概览指标断点、代理编辑/导入表单、设备表格、YAML 编辑区、系统日志、备份控件、横向溢出容器、关键 Vue 绑定等静态契约。
- `scripts/tests/admin-page-response-contracts.test.js` 已覆盖 WebSocket 消息只解析一次、概览/设备/日志刷新 single-flight 合并、旧快照防覆盖、错误响应不伪装为空列表、模板 REST 路由与批量 Apply、Host Isolation 操作契约等。
- 因此后续视觉实现应扩充缺失的结构/断点契约，不应重复建立一套与现有断言冲突的测试，也不能用静态契约替代真实视觉检查。

### 当前批次结论

- [x] 识别主要重复选择器和潜在 CSS 层叠风险区域。
- [x] 核对现有样式契约测试与管理端 JS 契约测试覆盖范围。
- [ ] 为主要重复选择器建立按源顺序和媒体查询分组的属性覆盖矩阵。
- [ ] 结合已确认的六页面预览，输出按依赖排序的 HTML/CSS/JS 一次性实施清单。
- [ ] 仓库代码修改仍需用户明确授权；当前只完成预览和只读审计，没有修改前端业务代码。

**状态：CSS 粗筛与现有静态测试覆盖审查完成；CSS 合并方案、代码实现及视觉回归未完成。**


## 第三轮集中批次：CSS 级联矩阵与 CI 状态（只读审计，2026-12-27）

### 样式资源顺序与覆盖规则

server/web/index.html 的样式加载顺序已复核为：Element Plus CSS → app.css → admin-theme.css。相同优先级且媒体条件同时匹配时，后加载的 admin-theme.css 声明优先于 app.css；但 specificity、!important、自定义属性继承和媒体条件仍会改变最终结果，不能只按文件顺序推断所有属性。

### 主要重复选择器级联矩阵

| 选择器/区域 | app.css 职责与覆盖 | admin-theme.css 职责与覆盖 | 整理原则 |
|---|---|---|---|
| .main | 桌面 flex/宽度/内边距/滚动；多个移动断点的宽度、内边距、横向溢出与高度修正 | 主题背景、桌面间距；移动端宽度和内边距覆盖 | 先确定唯一滚动容器，再合并断点；避免冲突的 overflow/height |
| .aside | 桌面侧栏宽度、背景、边框；1100px/760px 改变宽度、方向和定位 | 主题侧栏颜色、菜单视觉；移动端横向导航覆盖 | 结构布局与主题外观分离，桌面/移动各保留明确规则 |
| .top-bar | 基础排列、对齐、边框；后续外观和移动端间距覆盖 | 主题背景、边框、阴影及移动间距 | 基础结构只定义一次，主题通过变量表达外观 |
| .card-panel | 基础卡片间距、边框、背景、阴影；移动端 padding 多次调整 | 主题卡片表面和边框变量 | 结构间距单一来源，主题只负责视觉 token |
| .instance-row / .instance-list | 实例卡片网格、移动单列及多轮布局/兼容修正 | 实例卡片主题及不同宽度布局 | 结合实际 DOM 分批整理，不能按同名规则直接合并 |
| .group-tab | 标签尺寸、颜色、hover/active 状态 | 主题状态颜色、边框和移动尺寸 | 按 base/hover/active/danger/success 分组，颜色走变量 |
| .instance-actions | 操作区 flex/grid 与移动按钮排布 | 移动端纵向/网格切换、按钮宽度 | 先固定 DOM 顺序和语义，再定义断点布局 |
| .agent-detail-sections | 设备详情区基础两列布局 | 中间视口两列、窄屏单列 | 断点区间互斥且覆盖完整，防止平板规则被覆盖 |

### 已确认风险

- 两份 CSS 均有历史追加式覆盖；重复选择器不等于重复声明。
- app.css 的同一组件规则分散在全局、760px、600px、380px、1050px、1100px、1500px 等媒体条件；admin-theme.css 也有多个断点和主题规则交错。
- 部分后置规则用于移动端溢出、Safari 视口、实例卡片和操作按钮兼容。仅按 selector 名称去重会有回归风险。
- 本矩阵是静态源顺序/职责矩阵，不是浏览器 computed-style 报告；尚未计算所有 DOM 节点在各视口和主题下的最终样式。

### 后续统一实施批次（待授权）

1. 基础 token 与全局壳层：变量、侧栏、主内容滚动、顶部栏、导航。
2. 系统概览：统计卡、趋势/状态区、桌面表格与移动卡片。
3. 节点设备管理：列表、筛选、详情、设备状态与操作区。
4. 代理管理：筛选、分组、批量工具栏、桌面表格与移动卡片。
5. 配置管理及独立 Mihomo 模板：编辑器、版本/模板列表、批量 Apply 布局。
6. 系统运维：日志、备份、内核与维护操作。
7. 四主题与 760/600/380px 断点集中回归；补齐静态契约，最后进行真实浏览器视觉和交互验收。

实施仅调整表现层，不改变 API、权限、数据加载、业务操作、WebSocket ticket/握手、Ping/Pong、RPC 顺序、重连退避或断线恢复。

### 本轮状态

- [x] 确认 HTML 中 CSS 资源的实际加载顺序。
- [x] 对主要重复选择器按文件职责、断点和合并原则建立第一版矩阵。
- [x] 核对现有静态测试覆盖范围，避免重复建设。
- [ ] 逐条记录全部重复选择器的属性级最终覆盖值与 DOM 命中范围。
- [ ] 浏览器 computed-style、Performance trace、网络瀑布图及不同设备规模基准。
- [ ] 等待用户明确授权后执行 HTML/CSS/JS 表现层批量重构。

**状态：CSS 级联矩阵第一版完成；未修改任何前端业务代码。**


## 第四轮集中批次：属性级级联复核与 CI 结果（2026-12-27）

### 复核基线

- CSS 文件 SHA：app.css `6bd71576c40ff657e427b19a464921a11a21c8df`；admin-theme.css `1c01a07d8ad0a90e205d4002de80ff093d751606`。
- HTML 样式顺序仍为 Element Plus → app.css → admin-theme.css。以下判断基于当前源文件声明和加载顺序，不等同于浏览器 computed style。
- app.css 静态规则约 624 条，admin-theme.css 约 329 条。按完整选择器字符串统计的重复数：app.css：`.instance-row` 8、`.main` 6、`.card-panel` 6、`.aside` 5、`.top-bar` 5、`.instance-list` 5、`.instance-actions` 4、`.group-tab` 2；admin-theme.css：`.main` 3、`.top-bar` 3、`.group-tab` 3、`.instance-actions` 3、`.agent-detail-sections` 3、`.aside` 2、`.card-panel` 2、`.instance-list` 1、`.instance-row` 1。逗号组合选择器单独计数，不拆成多个简单选择器。

### 属性级覆盖核对（当前可确认范围）

| 组件 | app.css 声明职责 | admin-theme.css 后置覆盖/断点行为 | 处理结论 |
|---|---|---|---|
| `.main` | 基础 `min-width/flex/padding/overflow:auto`；窄屏多处重写宽度、内边距、横纵溢出和高度 | 桌面重置 padding/background；移动端重设 width/min-width/flex/padding | 必须先决定唯一滚动容器。保留移动端 `overflow-x:hidden/overflow-y:visible` 和安全区内边距的意图，统一规则前需浏览器验证滚动行为 |
| `.aside` | 桌面 244px；≤1100px 218px；≤760px 全宽、纵向壳层 | 后置桌面 236px；≤760px 再设全宽和 `flex:0 0 auto!important` | 同优先级 important 的后置宽度声明会覆盖前值；断点下仍有多个结构规则，整理时明确桌面/移动两个模式 |
| `.top-bar` | 初始右对齐；后续改为左右分布、64px 最小高度、背景/边框/阴影；多个窄屏间距修正 | 后置统一边框、背景、圆角、padding；≤760px 调整 margin/padding/gap | 结构、表面和断点分层；避免把主题背景/阴影硬编码进结构规则 |
| `.card-panel` | 基础 padding 22px；移动 15px；后续刷新覆盖到 24/15/13px 等 | 后置统一 21px；≤760px 15px | padding 是明显的历史追加覆盖点；需按页面密度统一 token，不可机械选最后一个值 |
| `.instance-row` | 从早期简单卡片演进到 flex 卡片、间距/边框/hover，再有多轮移动端与兼容规则 | 后置改为三列 grid；≤980px 两列并将操作区换行；≤760px 单列、操作区两列网格 | 以设备管理真实 DOM 为准，保留 980/760 两级布局语义；避免 app.css 旧卡片规则与主题 grid 规则互相覆盖 |
| `.instance-list` | 基础双列；窄屏单列；后续又有 gap/min-width 和设备卡片双列规则 | 后置定义 grid/gap，具体列数由组件/断点规则补充 | 列数需由一个明确断点矩阵控制，不能让不同页面共用同名选择器却承担不同列布局 |
| `.group-tab` | 基础尺寸、背景、hover/active/danger/success 色彩 | 后置主题 token 色彩、边框和尺寸；≤760px 及更窄断点继续缩小 | 状态颜色统一走主题 token；状态选择器需独立保留，避免 active/danger/success 被基础规则覆盖 |
| `.instance-actions` | 早期 flex 换行，后续 grid 双列等 | 后置桌面纵向按钮；≤980px 横向换行；≤760px 两列 grid | 这是有意的布局切换，不是简单重复；统一断点后应以触屏可用性和按钮数量验收 |
| `.agent-detail-sections` | app.css 无同名基础规则 | theme CSS 桌面双列、≤1100px 仍双列、≤760px 单列 | 保留平板双列、手机单列；核对 760px 边界与容器宽度，不再添加重复规则 |

### 当前确定的重构风险与优先级

1. **P0：滚动与视口** — `.main`、`.layout`、`html/body/#app` 的 overflow、height、min-height 和 safe-area 规则交错，优先做滚动容器矩阵和真实设备验证。
2. **P1：设备卡片结构** — `.instance-row/.instance-list/.instance-actions` 存在旧结构与新 grid 结构并存，先以实际 DOM 和断点行为建立单一布局来源。
3. **P1：主题表面与组件间距** — `.aside/.top-bar/.card-panel/.group-tab` 的固定颜色、padding 与主题 token 混用；结构与主题职责应分离。
4. **P2：设备详情断点** — `.agent-detail-sections` 规则较集中，主要核验 1100px/760px 行为和移动端单列。

### 自动化 CI 状态

- Installer Validation run `52112719346` 已完成；Agent runtime、Native S5M-Server installer、Local PostgreSQL 17 test runner 三个 jobs 全部 success。
- 该 run 对应提交 `f1a01d9f9b33948b49da54bb54f709ee347668f6`。随后提交 `c5a8d22743fc7f902b42ce723ddf87cb215caae5` 仅新增本台账文档；截至本次查询，没有发现该 docs-only SHA 对应的新 workflow run。不得将前一 SHA 的 CI 结果伪称为新 SHA 的独立验证。
- Run 链接：https://github.com/Tony855/S5M-Master/actions/runs/52112719346

### 本轮状态

- [x] 对主要重复选择器完成属性职责和后置覆盖行为的第二轮静态核对。
- [x] 明确 `.main` 滚动、设备卡片 grid、主题 token 和断点切换的重构优先级。
- [x] 复核上一台账提交触发的 Installer Validation，三个 jobs 全部成功。
- [ ] 为所有 CSS 重复规则建立完整逐属性 source-order/媒体条件表（当前矩阵覆盖主要高风险选择器，尚非全量）。
- [ ] 浏览器 computed-style、滚动/触控验收、Performance trace、网络瀑布图及不同设备规模基准。
- [ ] 用户明确授权后，执行六页面 HTML/CSS/JS 统一表现层重构和全量回归。

**状态：主要高风险选择器属性级复核完成；完整 CSS 全量矩阵、浏览器性能实测及授权后的视觉实现仍未完成。**


### 补充：组合选择器展开后的重复命中统计（2026-12-27）

上一节统计按完整规则前缀计数；为避免逗号组合选择器（例如 `.stat-card,.card-panel`）漏计，本次另按顶层逗号拆分后的选择器项重新统计。该统计不把函数参数中的逗号拆开，且只用于定位重复命中，不代表可删除规则。

- app.css 命中较多的选择器项：`.card-panel` 10、`.instance-panel` 10、`.main` 9、`.instance-row` 8、`.aside` 7、`.layout` 6、`.stat-card` 6、`.instance-list` 6、`.instance-actions` 6、`.docker-controls` 6、`.instance-row .instance-actions .el-button` 6、`.top-bar` 5、`.grid-cards` 5、`.docker-table-wrap` 5、`.token-panel` 5。
- admin-theme.css 命中较多的选择器项：`.instance-row` 5、`.group-tab` 5、`.stat-card` 4、`.card-panel` 4、`.aside` 3、`.aside .el-menu-item` 3、`.main` 3、`.top-bar` 3、`.instance-actions` 3、`.instance-actions .el-button` 3、`.agent-detail-sections` 3。
- 媒体条件分布并不只有单一 760px 断点：app.css 还包含 1100/1050/680/600/380px 与 1500px 最小宽度，以及 reduced-motion；admin-theme.css 还包含 980px、1100px、761–1100px 区间和 reduced-motion。必须先归并真实断点区间和组件职责，再改写 CSS。
- 以上为静态选择器项出现次数；属性级完整矩阵仍需记录每条声明的 source order、specificity、媒体条件、主题 scope 和命中 DOM。不得将该统计误读为“重复规则可删除数量”。


## 第五轮集中批次：CSS 重复选择器全量计数与高频项逐规则索引（静态解析，2026-12-27）

### 解析范围与可复核基线

- 本轮重新读取 dev 分支原始文件：`server/web/app.css`（Blob SHA `6bd71576c40ff657e427b19a464921a11a21c8df`）与 `server/web/admin-theme.css`（Blob SHA `1c01a07d8ad0a90e205d4002de80ff093d751606`）。解析保留注释和原始换行位置，按 CSS 块结构展开媒体查询，并把逗号组合选择器拆为独立 selector 项。
- 静态解析得到 app.css 664 条样式规则、admin-theme.css 345 条样式规则；共有 236 个 selector 项在至少一个文件中重复出现（同一 selector 在一个文件中出现两次或以上）。这是定位索引，不是“可删除规则数”。
- 规则数和重复 selector 数仅用于静态源代码审计；不包含浏览器 computed style、Shadow DOM 内部样式、运行时动态 class、Element Plus 注入样式的最终合成结果。

### 重复命中最高的 selector 逐规则索引

| Selector | app.css 规则数 / 行号与条件 | admin-theme.css 规则数 / 行号与条件 |
|---|---|---|
| `.instance-row` | 10 / L133 base {min-width:0; margin:0; padding:15px; background:#f8faff; border-color:#e3eaf5}<br>L242 base {position:relative; display:flex; flex-direction:column; gap:11px; padding:17px; border:1px solid #e5eaf3; border-radius:15px; background:#fff; box-shadow:0 4px 14px rgba(31,53,88,.035); transition:transform .16s,border-color .16s,box-shadow .16s}<br>L265 @media(max-width:760px) {padding:14px}<br>L862 base {min-width:0; height:100%; padding:18px; border:1px solid var(--border, #e5eaf2); border-radius:15px; background:linear-gradient(160deg, var(--surface, #fff) 0%, var(--surface-soft, #fbfcff) 100%); box-shadow:0 3px 12px rgba(16, 24, 40, .035); transition:border-color .18s ease, box-shadow .18s ease, transform .18s ease}<br>L960 @media (min-width: 1500px) {padding:19px}<br>L970 base {padding:13px; border-radius:12px; box-shadow:0 2px 8px rgba(16,24,40,.025)}<br>L989 @media (max-width: 760px) {padding:11px}<br>L1044 @media (max-width: 760px) {padding:13px; border-radius:12px}<br>L1130 @media (prefers-reduced-motion: reduce) {transition:none}<br>L1212 base {min-width:0} | 5 / L25 base {border-color:var(--border); border-radius:12px; background:#fff; box-shadow:none}<br>L114 base {display:grid; grid-template-columns:minmax(0,1.05fr) minmax(260px,.95fr) auto; gap:18px; align-items:center; padding:17px 18px; border:1px solid var(--theme-border,var(--border)); border-radius:13px; background:var(--theme-surface,#fff); box-shadow:var(--theme-shadow,none)}<br>L145 @media(max-width:980px) {grid-template-columns:minmax(0,1fr) minmax(0,1fr)}<br>L150 @media(max-width:760px) {grid-template-columns:minmax(0,1fr); gap:13px; padding:14px}<br>L160 @media(prefers-reduced-motion:reduce) {transition:none!important} |
| `.card-panel` | 10 / L23 base {min-width:0; background:var(--surface); border:1px solid var(--border); border-radius:var(--radius); box-shadow:var(--shadow)}<br>L28 base {padding:22px; margin-bottom:20px}<br>L78 @media(max-width:760px) {padding:15px; margin-bottom:14px}<br>L94 base {border-color:#e5eaf3; box-shadow:0 8px 26px rgba(20,35,65,.045)}<br>L100 base {padding:24px}<br>L107 @media(max-width:760px) {padding:15px}<br>L157 @media(max-width:380px) {padding:13px}<br>L219 @media(max-width:760px) {width:100%}<br>L282 base {box-sizing:border-box; min-width:0; max-width:100%}<br>L332 @media (max-width: 760px) {width:100%; min-width:0; max-width:100%} | 4 / L20 base {border:1px solid var(--border); border-radius:13px; background:#fff; box-shadow:var(--shadow); transition:border-color .16s,box-shadow .16s}<br>L23 base {padding:21px; margin-bottom:18px}<br>L35 @media(max-width:760px) {padding:15px}<br>L37 @media(prefers-reduced-motion:reduce) {transition:none!important} |
| `.main` | 9 / L19 base {min-width:0; flex:1; padding:26px clamp(16px,3vw,38px); overflow:auto}<br>L76 @media(max-width:760px) {padding:16px 12px 28px}<br>L92 base {padding-top:30px}<br>L107 @media(max-width:760px) {padding-top:14px}<br>L164 base {min-width:0; max-width:100%}<br>L218 @media(max-width:760px) {width:100%; padding:14px 12px calc(28px + env(safe-area-inset-bottom)); overflow-x:hidden; overflow-y:visible}<br>L282 base {box-sizing:border-box; min-width:0; max-width:100%}<br>L323 @media (max-width: 760px) {width:100%; min-width:0; max-width:100%; padding-left:12px; padding-right:12px; overflow-x:hidden; overflow-y:visible}<br>L449 @media (max-width: 760px) {height:auto; min-height:0; overflow-x:hidden; overflow-y:visible} | 3 / L12 base {padding:25px clamp(18px,3vw,42px) 42px; background:var(--bg)}<br>L35 @media(max-width:760px) {width:100%; min-width:0; flex:1 1 auto}<br>L35 @media(max-width:760px) {padding:14px 13px 28px} |
| `.aside` | 7 / L12 base {width:244px!important; flex:0 0 244px; background:#101827; color:#fff; display:flex; flex-direction:column; border-right:1px solid #1f2937}<br>L69 @media(max-width:1100px) {width:218px!important; flex-basis:218px}<br>L71 @media(max-width:760px) {width:100%!important; flex:0 0 auto; position:relative; top:auto; z-index:2; flex-direction:column; border-right:0; border-bottom:1px solid #273449}<br>L86 base {background:linear-gradient(180deg,#101a2d 0%,#172744 100%); border-right:1px solid #263653; box-shadow:8px 0 28px rgba(16,24,40,.04)}<br>L107 @media(max-width:760px) {border-right:0; border-bottom:1px solid #263653; box-shadow:0 8px 24px rgba(16,24,40,.08)}<br>L217 @media(max-width:760px) {position:relative; top:auto}<br>L675 @media (max-width: 760px) {width:100% !important; min-width:0; max-width:100%; overflow:visible} | 3 / L4 base {position:relative; z-index:3; width:236px!important; flex:0 0 236px; background:#fff; color:var(--text); border-right:1px solid var(--border); box-shadow:none}<br>L35 @media(max-width:760px) {width:100%!important; min-width:0; flex:0 0 auto!important; background:#fff; border-bottom:1px solid var(--border); box-shadow:none}<br>L318 @media(min-width:761px) and (max-width:1100px) {width:218px!important; flex:0 0 218px} |
| `.stat-card` | 6 / L23 base {min-width:0; background:var(--surface); border:1px solid var(--border); border-radius:var(--radius); box-shadow:var(--shadow)}<br>L24 base {padding:20px 21px; transition:transform .18s ease,box-shadow .18s ease}<br>L77 @media(max-width:760px) {padding:15px}<br>L94 base {border-color:#e5eaf3; box-shadow:0 8px 26px rgba(20,35,65,.045)}<br>L95 base {position:relative; overflow:hidden; padding:22px}<br>L645 @media(max-width:760px) {padding:14px 13px; border-radius:13px} | 4 / L20 base {border:1px solid var(--border); border-radius:13px; background:#fff; box-shadow:var(--shadow); transition:border-color .16s,box-shadow .16s}<br>L20 base {padding:19px 20px}<br>L35 @media(max-width:760px) {padding:14px}<br>L37 @media(prefers-reduced-motion:reduce) {transition:none!important} |
| `.instance-panel` | 10 / L164 base {min-width:0; max-width:100%}<br>L165 base {overflow:visible}<br>L193 @media(max-width:760px) {min-width:0}<br>L220 @media(max-width:760px) {overflow:visible; contain:none}<br>L239 base {padding:clamp(15px,2vw,24px); background:linear-gradient(180deg,#fff 0%,#fbfcff 100%)}<br>L282 base {box-sizing:border-box; min-width:0; max-width:100%}<br>L288 base {display:block !important; height:auto !important; min-height:0 !important; overflow:visible !important; contain:none !important; margin-bottom:16px}<br>L332 @media (max-width: 760px) {width:100%; min-width:0; max-width:100%}<br>L376 @media (max-width: 380px) {padding:13px}<br>L455 @media (max-width: 760px) {position:relative; display:block; height:auto; flex:none; transform:none} | 0 / — |
| `.top-bar` | 6 / L20 base {min-height:54px; display:flex; justify-content:flex-end; align-items:center; gap:12px; margin:0 0 26px; padding:0 0 16px; border-bottom:1px solid var(--border)}<br>L76 @media(max-width:760px) {margin-bottom:18px; padding-bottom:12px; min-height:42px}<br>L93 base {background:rgba(255,255,255,.72); border:1px solid rgba(228,233,242,.9); border-radius:14px; padding:12px 16px; margin-bottom:25px; box-shadow:0 4px 18px rgba(16,24,40,.025); backdrop-filter:blur(10px)}<br>L107 @media(max-width:760px) {border-radius:11px; padding:10px 12px; margin-bottom:16px}<br>L229 base {display:flex; align-items:center; justify-content:space-between; gap:16px; min-height:64px; padding:10px 14px; margin-bottom:22px; border:1px solid rgba(224,231,241,.95); border-radius:16px; background:rgba(255,255,255,.88); box-shadow:0 6px 22px rgba(16,24,40,.035); backdrop-filter:blur(12px)}<br>L262 @media(max-width:760px) {min-height:56px; padding:8px 10px; margin-bottom:16px; border-radius:13px} | 3 / L12 base {min-height:54px; margin:0 0 28px; padding:8px 12px 8px 16px; border:1px solid var(--border); border-radius:12px; background:#fff; box-shadow:none; backdrop-filter:none}<br>L35 @media(max-width:760px) {margin-bottom:20px; padding:7px 9px 7px 12px; border-radius:10px}<br>L69 @media(max-width:760px) {gap:8px} |
| `.instance-actions` | 6 / L136 base {display:flex; flex-wrap:wrap; gap:7px; margin-top:12px}<br>L248 base {display:grid; grid-template-columns:minmax(0,1fr) auto; gap:8px; margin-top:auto; padding-top:2px}<br>L265 @media(max-width:760px) {grid-template-columns:minmax(0,1fr) minmax(0,1fr)}<br>L1213 base {display:flex; align-items:center; justify-content:space-between; gap:8px; flex-wrap:wrap}<br>L1217 base {align-items:stretch}<br>L1229 @media(max-width:600px) {grid-template-columns:minmax(0,1fr) minmax(0,1fr)} | 3 / L127 base {display:flex; flex-direction:column; gap:7px; min-width:132px}<br>L146 @media(max-width:980px) {grid-column:1/-1; flex-direction:row; flex-wrap:wrap}<br>L152 @media(max-width:760px) {display:grid; grid-template-columns:repeat(2,minmax(0,1fr))} |
| `body` | 7 / L3 base {min-height:100%; margin:0; background:var(--bg); color:var(--text); font-family:Inter,-apple-system,BlinkMacSystemFont,"Segoe UI","Microsoft YaHei",sans-serif; font-size:14px}<br>L4 base {line-height:1.55}<br>L85 base {background:linear-gradient(135deg,#f4f7fc 0%,#eef3fa 100%)}<br>L160 base {width:100%; max-width:100%; min-width:0}<br>L162 base {overflow-x:clip; min-height:100%; -webkit-text-size-adjust:100%}<br>L278 base {min-width:0; max-width:100%}<br>L438 @media (max-width: 760px) {height:auto; min-height:100%; overflow-x:hidden; overflow-y:auto} | 1 / L3 base {background:var(--bg); color:var(--text)} |
| `.layout` | 6 / L11 base {min-height:100vh; display:flex; background:var(--bg)}<br>L71 @media(max-width:760px) {min-height:100dvh; min-height:100svh; flex-direction:column; overflow:visible}<br>L164 base {min-width:0; max-width:100%}<br>L282 base {box-sizing:border-box; min-width:0; max-width:100%}<br>L317 @media (max-width: 760px) {display:flex; flex-direction:column; width:100%; max-width:100%}<br>L444 @media (max-width: 760px) {height:auto; min-height:100vh; overflow:visible} | 2 / L3 base {background:var(--bg)}<br>L35 @media(max-width:760px) {width:100%; min-width:0; flex-direction:column} |
| `.instance-list` | 6 / L132 base {display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:12px}<br>L151 @media(max-width:760px) {grid-template-columns:minmax(0,1fr)}<br>L166 base {min-width:0}<br>L241 base {gap:14px}<br>L282 base {box-sizing:border-box; min-width:0; max-width:100%}<br>L856 base {display:grid; grid-template-columns:repeat(2, minmax(0, 1fr)); align-items:start; gap:16px} | 1 / L113 base {display:grid; gap:12px} |
| `.instance-actions .el-button` | 4 / L154 @media(max-width:760px) {flex:1}<br>L249 base {min-height:34px}<br>L1221 base {min-width:0; white-space:normal}<br>L1230 @media(max-width:600px) {width:100%; min-height:40px; padding:8px 6px} | 3 / L128 base {margin:0; width:100%}<br>L147 @media(max-width:980px) {width:auto; flex:1}<br>L153 @media(max-width:760px) {width:100%; min-height:34px} |
| `html` | 5 / L3 base {min-height:100%; margin:0; background:var(--bg); color:var(--text); font-family:Inter,-apple-system,BlinkMacSystemFont,"Segoe UI","Microsoft YaHei",sans-serif; font-size:14px}<br>L160 base {width:100%; max-width:100%; min-width:0}<br>L161 base {overflow-x:clip}<br>L278 base {min-width:0; max-width:100%}<br>L438 @media (max-width: 760px) {height:auto; min-height:100%; overflow-x:hidden; overflow-y:auto} | 1 / L3 base {background:var(--bg); color:var(--text)} |
| `.logo` | 4 / L13 base {padding:26px 22px 23px; font-size:19px; font-weight:800; letter-spacing:-.5px; color:#fff; border-bottom:1px solid rgba(255,255,255,.09)}<br>L72 @media(max-width:760px) {padding:13px 16px; font-size:16px; border-bottom:0}<br>L87 base {font-size:20px; letter-spacing:-.7px; padding-top:28px}<br>L107 @media(max-width:760px) {padding:13px 16px 10px} | 2 / L5 base {display:flex; align-items:center; gap:12px; padding:24px 22px 22px; border-bottom:1px solid var(--border); color:var(--text); font-size:inherit; letter-spacing:0}<br>L35 @media(max-width:760px) {padding:12px 15px 9px} |
| `.aside .el-menu-item` | 3 / L16 base {height:46px; line-height:46px; margin:3px 0; border-radius:9px; color:#aab6c9; font-weight:550}<br>L74 @media(max-width:760px) {flex:0 0 auto; height:42px; line-height:42px; margin:0; padding:0 13px!important; border-radius:8px; white-space:nowrap}<br>L89 base {position:relative; transition:background .18s ease,color .18s ease,transform .18s ease} | 3 / L8 base {display:flex; align-items:center; gap:12px; height:44px; line-height:44px; margin:3px 0; padding:0 13px!important; border-radius:9px; color:#66748a; font-size:13px; font-weight:600; transition:background .15s,color .15s}<br>L35 @media(max-width:760px) {height:40px; line-height:40px; padding:0 11px!important; font-size:12px}<br>L37 @media(prefers-reduced-motion:reduce) {transition:none!important} |
| `.stat-value` | 4 / L27 base {font-size:clamp(23px,2vw,30px); font-weight:800; line-height:1.2; letter-spacing:-.7px; font-variant-numeric:tabular-nums}<br>L77 @media(max-width:760px) {font-size:22px}<br>L99 base {letter-spacing:-1px}<br>L647 @media(max-width:760px) {font-size:clamp(19px,5.6vw,24px); letter-spacing:-.6px; overflow-wrap:anywhere} | 2 / L22 base {color:#1c2940; font-size:27px; font-weight:750; letter-spacing:-.8px}<br>L35 @media(max-width:760px) {font-size:22px} |
| `.group-tab` | 2 / L50 base {appearance:none; display:inline-flex; align-items:center; justify-content:center; min-height:40px; padding:7px 13px; border-radius:8px; background:#f1f5f9; color:#475569; font:inherit; font-size:12px; font-weight:650; cursor:pointer; white-space:nowrap; border:1px solid transparent; transition:background .16s,border-color .16s,color .16s}<br>L1166 @media(max-width:760px) {min-height:42px; padding:8px 12px} | 4 / L31 base {min-height:36px; border-radius:8px; background:#f4f6fa; color:#65738a}<br>L78 base {min-height:34px; padding:7px 12px; border:1px solid var(--theme-border,var(--border)); border-radius:9px; background:var(--theme-muted,#f8f9fc); color:var(--theme-sub,var(--sub)); font-size:12px; font-weight:600; transition:background .16s ease,border-color .16s ease,color .16s ease}<br>L104 @media(max-width:760px) {min-height:32px; padding:6px 9px; font-size:11px}<br>L160 @media(prefers-reduced-motion:reduce) {transition:none!important} |
| `.docker-controls` | 6 / L138 base {display:flex; gap:10px; align-items:center}<br>L152 @media(max-width:760px) {align-items:stretch; flex-direction:column}<br>L169 base {box-sizing:border-box; width:100%; min-width:0; max-width:100%}<br>L197 @media(max-width:760px) {display:flex; flex-direction:column; align-items:stretch; gap:10px}<br>L250 base {padding:13px; border:1px solid #e7ecf5; background:#f8faff; border-radius:13px}<br>L266 @media(max-width:760px) {padding:10px} | 0 / — |
| `.instance-row:hover` | 5 / L243 base {transform:translateY(-2px); border-color:#c6d7fa; box-shadow:0 12px 24px rgba(31,53,88,.075)}<br>L872 base {border-color:#cbd7e8; box-shadow:0 9px 24px rgba(16, 24, 40, .075); transform:translateY(-1px)}<br>L971 base {box-shadow:0 5px 14px rgba(16,24,40,.05)}<br>L1045 @media (max-width: 760px) {transform:none}<br>L1131 @media (prefers-reduced-motion: reduce) {transform:none} | 1 / L25 base {transform:none; border-color:#d6e0ef; box-shadow:0 4px 14px rgba(24,39,75,.04)} |
| `.instance-summary-secondary` | 4 / L749 base {display:flex; flex-wrap:wrap; align-items:center; gap:6px 14px}<br>L757 base {margin-top:5px; justify-content:space-between}<br>L784 @media (max-width: 600px) {align-items:flex-start; flex-direction:column; gap:4px}<br>L1217 base {align-items:stretch} | 2 / L122 base {display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:9px 14px}<br>L151 @media(max-width:760px) {grid-template-columns:repeat(2,minmax(0,1fr))} |
| `.instance-row .instance-actions .el-button` | 6 / L950 base {margin-left:0}<br>L954 base {min-height:32px; border-radius:8px}<br>L981 base {min-height:30px; font-weight:550}<br>L986 @media (min-width: 761px) {flex:1 1 calc(50% - 7px)}<br>L995 @media (max-width: 760px) {min-height:34px; font-size:12px}<br>L1050 @media (max-width: 760px) {width:100%; margin:0; padding-left:7px; padding-right:7px} | 0 / — |
| `.instance-row .instance-identity-top .agent-code` | 6 / L1016 base {min-width:0; font-size:15px; line-height:1.35; font-weight:750; letter-spacing:-.015em; overflow-wrap:anywhere}<br>L1058 @media (max-width: 760px) {font-size:14px}<br>L1065 @media (max-width: 380px) {font-size:13px}<br>L1312 base {color:#2563eb; font-size:21px; line-height:1.3; font-weight:800; letter-spacing:.01em}<br>L1342 @media (max-width: 760px) {font-size:19px}<br>L1347 @media (max-width: 380px) {font-size:18px} | 0 / — |
| `.agent-code` | 4 / L6 base {font-family:"SFMono-Regular",Consolas,"Liberation Mono",monospace}<br>L37 base {font-weight:750; color:var(--brand); overflow-wrap:anywhere}<br>L168 base {overflow-wrap:anywhere; word-break:break-word}<br>L245 base {font-size:13px; letter-spacing:.1px} | 1 / L117 base {font-size:14px; font-weight:750; letter-spacing:.01em; color:var(--theme-text,var(--text)); overflow-wrap:anywhere} |
| `.login-card` | 4 / L8 base {width:min(100%,420px); padding:36px; background:rgba(255,255,255,.94); border:1px solid rgba(255,255,255,.8); border-radius:22px; box-shadow:0 24px 70px rgba(15,23,42,.12)}<br>L82 @media(max-width:380px) {padding:28px 22px}<br>L111 base {width:min(100%,430px); padding:clamp(24px,6vw,40px); border:1px solid rgba(255,255,255,.75); border-radius:24px; background:rgba(255,255,255,.97); box-shadow:0 28px 90px rgba(0,0,0,.25)}<br>L145 @media(max-width:760px) {padding:26px 22px; border-radius:20px} | 1 / L33 base {border:1px solid #e7ebf2; border-radius:18px; background:#fff; box-shadow:0 14px 44px rgba(25,42,75,.08)} |
| `.aside .el-menu` | 3 / L15 base {border:0; background:transparent; padding:14px 10px}<br>L73 @media(max-width:760px) {display:flex; overflow-x:auto; gap:4px; padding:0 8px 8px; scrollbar-width:thin}<br>L682 @media (max-width: 760px) {display:flex; flex-flow:row nowrap; align-items:center; width:100%; min-width:0; max-width:100%; overflow-x:auto; overflow-y:visible; gap:4px; padding:0 10px 10px; box-sizing:border-box; -webkit-overflow-scrolling:touch; overscroll-behavior-x:contain} | 2 / L8 base {padding:18px 12px; background:transparent}<br>L35 @media(max-width:760px) {padding:0 8px 8px; gap:3px} |
| `.grid-cards` | 5 / L22 base {display:grid; grid-template-columns:repeat(4,minmax(0,1fr)); gap:16px; margin-bottom:22px}<br>L69 @media(max-width:1100px) {grid-template-columns:repeat(2,minmax(0,1fr))}<br>L77 @media(max-width:760px) {grid-template-columns:repeat(2,minmax(0,1fr)); gap:10px}<br>L82 @media(max-width:380px) {grid-template-columns:1fr}<br>L644 @media(max-width:760px) {gap:10px; margin-bottom:14px} | 0 / — |
| `.stat-title` | 4 / L26 base {min-height:22px; display:flex; align-items:center; gap:8px; color:var(--sub); font-size:12px; font-weight:650; letter-spacing:.15px; margin-bottom:14px}<br>L77 @media(max-width:760px) {font-size:11px; margin-bottom:10px}<br>L98 base {letter-spacing:.1px}<br>L646 @media(max-width:760px) {min-height:30px; align-items:flex-start; font-size:11px; line-height:1.45; letter-spacing:0; margin-bottom:8px} | 1 / L21 base {margin-bottom:12px; color:#8290a4; font-size:11px; font-weight:650} |
| `.card-title` | 4 / L29 base {display:flex; justify-content:space-between; align-items:center; gap:12px; flex-wrap:wrap; margin-bottom:20px; padding-bottom:15px; border-bottom:1px solid var(--border); font-size:16px; font-weight:750; letter-spacing:-.2px}<br>L78 @media(max-width:760px) {font-size:15px; margin-bottom:15px; padding-bottom:12px}<br>L101 base {font-size:15px; letter-spacing:0}<br>L222 @media(max-width:760px) {align-items:center} | 1 / L23 base {margin-bottom:17px; padding-bottom:13px; border-bottom:1px solid #edf0f5; color:#26344c; font-size:14px; font-weight:750} |
| `.el-dialog` | 4 / L44 base {border-radius:16px; overflow:hidden}<br>L80 @media(max-width:760px) {width:calc(100vw - 24px)!important; margin:12px auto!important}<br>L106 base {box-shadow:0 24px 80px rgba(16,24,40,.18)}<br>L371 @media (max-width: 760px) {max-width:calc(100vw - 24px)} | 1 / L29 base {border:1px solid var(--border); border-radius:14px; box-shadow:0 18px 55px rgba(20,35,65,.14)} |
| `.el-table th.el-table__cell` | 3 / L46 base {color:#64748b; font-size:12px; font-weight:750}<br>L47 base {padding:12px 0}<br>L104 base {background:#f7f9fd!important} | 2 / L30 base {color:#78869b; font-size:11px; font-weight:700}<br>L30 base {padding:11px 0} |
| `.group-tabs` | 3 / L49 base {display:flex; gap:8px; overflow-x:auto; margin-bottom:18px; padding:2px 1px 12px; border-bottom:1px solid var(--border)}<br>L1156 base {align-items:center; max-width:100%; overscroll-behavior-x:contain; -webkit-overflow-scrolling:touch}<br>L1165 @media(max-width:760px) {gap:7px; margin-bottom:14px; padding-bottom:10px} | 2 / L77 base {display:flex; align-items:center; gap:7px; flex-wrap:wrap; margin:16px 0 12px; padding:4px 0}<br>L103 @media(max-width:760px) {gap:6px; margin:12px 0} |
| `.proxy-mobile-card` | 4 / L54 base {display:none; background:var(--surface); border:1px solid var(--border); border-radius:12px; padding:16px; margin-bottom:12px; box-shadow:var(--shadow)}<br>L79 @media(max-width:760px) {display:block}<br>L1160 base {min-width:0}<br>L1167 @media(max-width:760px) {padding:14px} | 1 / L89 base {margin:10px 0; padding:14px; border:1px solid var(--theme-border,var(--border)); border-radius:12px; background:var(--theme-surface,#fff); box-shadow:var(--theme-shadow,none)} |
| `.docker-table-wrap` | 5 / L141 base {width:100%; overflow-x:auto; border-radius:10px}<br>L169 base {box-sizing:border-box; width:100%; min-width:0; max-width:100%}<br>L177 base {display:block; overflow-x:auto; overflow-y:hidden; -webkit-overflow-scrolling:touch; overscroll-behavior-x:contain}<br>L210 @media(max-width:760px) {width:100%; max-width:100%}<br>L253 base {margin-top:12px; border:1px solid #e6ebf3; background:#fff; box-shadow:0 3px 12px rgba(16,24,40,.025)} | 0 / — |
| `.token-panel` | 5 / L164 base {min-width:0; max-width:100%}<br>L220 @media(max-width:760px) {overflow:visible; contain:none}<br>L282 base {box-sizing:border-box; min-width:0; max-width:100%}<br>L332 @media (max-width: 760px) {width:100%; min-width:0; max-width:100%}<br>L376 @media (max-width: 380px) {padding:13px} | 0 / — |
| `.admin-avatar` | 4 / L233 base {width:34px; height:34px; border-radius:10px}<br>L234 @media(max-width:760px) {width:30px; height:30px; border-radius:8px}<br>L236 base {display:grid; place-items:center; width:36px; height:36px; border-radius:11px; background:linear-gradient(145deg,#6ca5ff,#356df3); color:white; font-weight:850}<br>L264 @media(max-width:760px) {width:32px; height:32px; border-radius:9px} | 1 / L15 base {width:32px; height:32px; border-radius:9px; background:#eaf0fc; color:#315fce; font-size:13px; box-shadow:none} |

### 本轮结论与执行边界

- 已将“重复选择器粗筛”推进为带原始行号、媒体条件和声明属性的静态索引；其中 `.main`、`.aside`、`.layout`、`html/body/#app` 仍是滚动与视口优先风险，`.instance-row/.instance-list/.instance-actions` 是设备卡片布局风险，`.card-panel/.stat-card/.top-bar/.group-tab` 是主题与间距职责风险。
- 静态索引中某条规则仅包含补充属性（例如 `min-width:0`、`transition:none`）时，不能据此判断它可以合并或删除；必须同时检查选择器 specificity、`!important`、主题 scope、继承、自定义属性、媒体区间交集和真实 DOM 命中。
- 本轮没有修改 CSS/HTML/JS，也没有改变页面/API/WebSocket/权限/业务行为。由于当前没有可用的浏览器 computed-style、Performance trace、网络瀑布图和真实设备规模数据，不能声称完成最终层叠验证或性能定位。

### 集中批量处理的剩余任务（按依赖排序）

1. **P0 浏览器证据批次**：取得可用的管理后台登录态浏览器会话；记录首屏 ticket、WebSocket 握手、首个页面 RPC、Vue 首次稳定渲染分段时间及网络瀑布图；分别验证 1440px、1024px、768px、390px、360px 视口的页面滚动和横向溢出。若无法取得会话/测试环境，明确标记为环境阻塞，不以静态分析替代。
2. **P1 CSS 统一实现批次（需用户明确授权）**：先收敛 html/body/#app/.layout/.main 的唯一滚动责任，再统一侧栏/顶部栏和卡片主题变量；随后统一设备列表/卡片/操作区断点；最后处理代理、配置、模板、运维页面组件。每一批保留原业务 DOM、API、权限和交互语义。
3. **P1 前端自动化批次（实现后执行）**：复用现有 `admin-ui-style-contract.test.py` 与 `admin-page-response-contracts.test.js`，只补缺失的 DOM 结构、断点和滚动容器断言；执行 JS 语法、样式契约、Server CI、Installer Validation 和文档验证。每条 CI 结论必须绑定实际 head SHA。
4. **P2 性能容量批次**：在可控测试数据下比较 30/100/500/1000 台设备规模的状态事件吞吐、主线程长任务、列表渲染和 RPC/数据库队列等待；测量前不设定虚构的性能数字或预判需要索引缓存/虚拟列表。
5. **最终验收批次**：四主题、桌面/平板/手机、键盘操作、弹窗/表单/批量操作、WebSocket 断线恢复和滚动行为完成浏览器回归后，才可关闭视觉/性能事项。

### 当前状态

- [x] 两份 CSS 原始文件重新读取并记录 Blob SHA。
- [x] 静态解析重复 selector 项、原始行号、媒体条件和声明属性；形成可追溯索引。
- [ ] 浏览器 computed-style、网络瀑布图、Performance trace 和多设备规模实测。
- [ ] 经用户明确授权后，执行六页面表现层统一批量实现。
- [ ] 实现后同一业务 SHA 的自动化 CI 与真实浏览器回归。

**状态：静态 CSS 重复规则索引已完成；浏览器证据与代码实现仍未完成。本轮只更新台帐，不修改产品代码。**


## 第六轮集中批次：剩余重复选择器逐规则索引（2026-12-27）

### 本轮覆盖范围
- CSS 基线未变化：`app.css` Blob `6bd71576c40ff657e427b19a464921a11a21c8df`；`admin-theme.css` Blob `1c01a07d8ad0a90e205d4002de80ff093d751606`。静态解析得到 664 / 345 条规则；重复 selector 项总数 236。前一轮已展开 36 个高频项，本轮补齐剩余 200 个 selector 项。
- 以下按选择器列出两份文件的全部命中规则（原始行号、媒体条件、声明属性）。同一选择器多条规则可能是断点补充或状态样式，不自动等于冲突或可删除项。

### 剩余选择器完整索引

| Selector | app.css 命中规则 | admin-theme.css 命中规则 |
|---|---|---|
| `*` | L1 base {box-sizing:border-box}<br>L1132 @media (prefers-reduced-motion: reduce) {scroll-behavior:auto !important; animation-duration:.01ms !important; animation-iteration-count:1 !important; transition-duration:.01ms !important} | — |
| `.agent-token` | L6 base {font-family:"SFMono-Regular",Consolas,"Liberation Mono",monospace}<br>L38 base {background:#eef2f7; border:1px solid #e2e8f0; padding:11px 13px; border-radius:8px; font-size:12px; color:#475569; overflow-wrap:anywhere} | — |
| `.login-wrap` | L7 base {min-height:100vh; display:grid; place-items:center; padding:24px; background:radial-gradient(ellipse at 15% 10%,#dbeafe 0,transparent 42%),radial-gradient(ellipse at 90% 90%,#e0e7ff 0,transparent 40%),var(--bg)}<br>L110 base {position:relative; isolation:isolate; overflow:hidden; padding:22px; background:radial-gradient(ellipse at 15% 10%,rgba(96,165,250,.30),transparent 38%),radial-gradient(ellipse at 90% 88%,rgba(129,140,248,.24),transparent 38%),linear-gradient(145deg,#101a2d,#172744 55%,#1c3154)} | L33 base {background:radial-gradient(ellipse at 15% 10%,rgba(49,95,206,.08),transparent 38%),linear-gradient(145deg,#f5f7fb,#edf1f8)} |
| `.login-title` | L9 base {text-align:left; font-size:25px; font-weight:800; letter-spacing:-.6px; margin-bottom:8px}<br>L114 base {margin:0; color:#111827; font-size:27px; font-weight:850; letter-spacing:-.8px}<br>L146 @media(max-width:760px) {font-size:24px}<br>L157 @media(max-width:380px) {font-size:22px} | — |
| `.login-title:after` | L10 base {content:"S5M Proxy Control"; display:block; margin-top:7px; font-size:12px; font-weight:500; letter-spacing:1.6px; text-transform:uppercase; color:var(--sub)}<br>L115 base {content:none} | — |
| `.logo:after` | L14 base {content:"CONTROL CENTER"; display:block; margin-top:5px; font-size:10px; font-weight:600; letter-spacing:2px; color:#8da0bc}<br>L72 @media(max-width:760px) {display:none} | L5 base {display:none; content:none} |
| `.aside .el-menu-item:hover` | L17 base {background:#1d293b; color:#fff}<br>L90 base {transform:translateX(2px)} | L9 base {background:#f5f7fb; color:#24334d; transform:none} |
| `.aside .el-menu-item.is-active` | L18 base {background:#243b60; color:#fff; border-right:0; box-shadow:inset 3px 0 #60a5fa}<br>L75 @media(max-width:760px) {box-shadow:inset 0 -2px #60a5fa; background:#243b60}<br>L91 base {background:linear-gradient(90deg,rgba(67,122,245,.28),rgba(67,122,245,.10)); box-shadow:inset 3px 0 #6ea5ff; color:#fff} | L10 base {background:#edf3ff; color:#2e5bc2; box-shadow:none; font-weight:700} |
| `.stat-card:hover` | L25 base {transform:translateY(-2px); box-shadow:0 12px 30px rgba(15,23,42,.07)}<br>L97 base {border-color:#d6e2f7; box-shadow:0 13px 32px rgba(20,35,65,.07)} | L21 base {transform:none; border-color:#dce4f1; box-shadow:0 5px 16px rgba(24,39,75,.045)} |
| `.mihomo-body` | L30 base {display:flex; align-items:center; justify-content:space-between; gap:12px}<br>L79 @media(max-width:760px) {align-items:flex-start; flex-direction:column} | — |
| `.mihomo-version` | L31 base {font-size:21px; font-weight:800; white-space:nowrap}<br>L79 @media(max-width:760px) {font-size:18px} | — |
| `.status-badge` | L32 base {display:inline-flex; align-items:center; gap:5px; font-size:11px; padding:3px 9px; border-radius:999px; font-weight:700; margin-left:4px}<br>L246 base {padding:5px 10px; font-size:11px; letter-spacing:.1px} | L24 base {margin-left:0; padding:4px 8px; border-radius:6px; font-size:10px; font-weight:700} |
| `.el-button` | L39 base {font-weight:600; border-radius:8px; transition:background .16s,border-color .16s,transform .16s}<br>L102 base {min-height:32px} | L26 base {border-radius:8px; font-weight:600; box-shadow:none!important}<br>L37 @media(prefers-reduced-motion:reduce) {transition:none!important} |
| `.el-button--primary` | L41 base {--el-button-bg-color:var(--brand); --el-button-border-color:var(--brand); --el-button-hover-bg-color:var(--brand-strong); --el-button-hover-border-color:var(--brand-strong)}<br>L103 base {box-shadow:0 3px 8px rgba(53,109,243,.16)} | L26 base {--el-button-bg-color:#315fce; --el-button-border-color:#315fce; --el-button-hover-bg-color:#244cae; --el-button-hover-border-color:#244cae} |
| `.el-dialog__header` | L44 base {padding:22px 24px 14px; margin-right:0; border-bottom:1px solid var(--border)}<br>L80 @media(max-width:760px) {padding:18px 16px 12px} | L29 base {padding:20px 22px 13px} |
| `.el-dialog__body` | L44 base {padding:22px 24px}<br>L80 @media(max-width:760px) {padding:16px} | L29 base {padding:20px 22px} |
| `.el-dialog__footer` | L44 base {padding:14px 24px 22px; border-top:1px solid var(--border)}<br>L80 @media(max-width:760px) {padding:12px 16px 16px} | L29 base {padding:13px 22px 19px} |
| `.group-tab.active` | L51 base {background:var(--brand-soft); color:var(--brand-strong); border-color:#bfdbfe} | L31 base {background:#edf3ff; color:#315fce; border-color:#dce7fb}<br>L80 base {border-color:transparent; background:var(--theme-brand-soft,#edf3ff); color:var(--theme-brand,#315fce)} |
| `.proxy-mobile-row` | L55 base {display:flex; gap:10px; margin-bottom:9px; font-size:13px}<br>L1161 base {align-items:flex-start}<br>L1168 @media(max-width:760px) {gap:8px} | L90 base {display:grid; grid-template-columns:minmax(88px, .38fr) minmax(0,1fr); gap:12px; padding:7px 0; border-bottom:1px solid var(--theme-border,var(--border))} |
| `.proxy-mobile-label` | L55 base {color:var(--sub); width:78px; flex-shrink:0}<br>L1169 @media(max-width:760px) {width:74px} | L92 base {color:var(--theme-sub,var(--sub)); font-size:12px} |
| `.proxy-mobile-value` | L55 base {color:var(--text); overflow-wrap:anywhere; flex:1}<br>L1162 base {min-width:0} | L93 base {min-width:0; color:var(--theme-text,var(--text)); font-size:13px; overflow-wrap:anywhere} |
| `.node-config-section>summary` | L62 base {display:flex; align-items:center; justify-content:space-between; gap:12px; padding:14px 16px; cursor:pointer; list-style:none; font-weight:650} | L134 base {display:flex; align-items:center; justify-content:space-between; gap:12px; padding:13px 15px; cursor:pointer; color:var(--theme-text,var(--text)); font-weight:650; list-style:none}<br>L155 @media(max-width:760px) {align-items:flex-start} |
| `.node-config-section>summary small` | L66 base {margin-left:auto; color:var(--sub); font-size:12px; font-weight:450; text-align:right} | L138 base {color:var(--theme-sub,var(--sub)); font-size:11px; font-weight:400; text-align:right}<br>L156 @media(max-width:760px) {max-width:44%} |
| `.logo:before` | L88 base {content:"S5"; display:inline-grid; place-items:center; width:34px; height:34px; margin-right:10px; border-radius:11px; background:linear-gradient(145deg,#6ca5ff,#356df3); font-size:14px; letter-spacing:0; vertical-align:middle; box-shadow:0 6px 16px rgba(53,109,243,.3)}<br>L107 @media(max-width:760px) {width:29px; height:29px; border-radius:9px} | L5 base {display:none; content:none} |
| `.login-mark` | L113 base {display:grid; place-items:center; width:54px; height:54px; flex:0 0 54px; border-radius:16px; background:linear-gradient(145deg,#70a7ff,#356df3); color:white; font-size:21px; font-weight:850; box-shadow:0 10px 22px rgba(53,109,243,.28)}<br>L157 @media(max-width:380px) {width:46px; height:46px; flex-basis:46px} | L33 base {background:#315fce; box-shadow:none} |
| `.section-hint` | L123 base {font-size:12px; font-weight:500; color:var(--sub)}<br>L155 @media(max-width:760px) {font-size:11px} | — |
| `.token-create-row` | L124 base {display:flex; align-items:stretch; gap:10px}<br>L147 @media(max-width:760px) {flex-direction:column}<br>L1226 @media(max-width:600px) {display:grid; grid-template-columns:minmax(0,1fr); gap:9px} | — |
| `.generated-token-box` | L127 base {display:flex; align-items:center; justify-content:space-between; gap:14px; margin-top:16px; padding:15px; background:#f0fdf4; border:1px solid #bbf7d0; border-radius:12px; color:#166534}<br>L149 @media(max-width:760px) {align-items:stretch; flex-direction:column} | — |
| `.generated-token-value` | L129 base {font-family:ui-monospace,SFMono-Regular,Consolas,monospace; overflow-wrap:anywhere; word-break:break-word}<br>L168 base {overflow-wrap:anywhere; word-break:break-word} | — |
| `.subsection-heading` | L130 base {display:flex; align-items:center; justify-content:space-between; gap:10px; margin:20px 0 12px; font-size:14px; font-weight:800; color:#25324a}<br>L223 @media(max-width:760px) {flex-wrap:wrap} | — |
| `.instance-main` | L134 base {display:flex; align-items:center; justify-content:space-between; gap:8px; flex-wrap:wrap; margin-bottom:10px}<br>L244 base {margin:0; padding-bottom:11px; border-bottom:1px solid #edf1f7} | L115 base {min-width:0} |
| `.instance-token` | L135 base {padding:9px 10px; background:#eef2f7; border-radius:8px; color:#475569; font:12px/1.5 ui-monospace,SFMono-Regular,Consolas,monospace; overflow-wrap:anywhere; word-break:break-word}<br>L168 base {overflow-wrap:anywhere; word-break:break-word}<br>L247 base {border:1px solid #e7edf5; background:#f8fafc; color:#64748b; border-radius:9px; padding:10px 11px; font-size:11px} | — |
| `.docker-controls .el-select` | L139 base {flex:1; min-width:0}<br>L203 @media(max-width:760px) {box-sizing:border-box; width:100%; max-width:100%; margin-left:0}<br>L251 base {min-width:200px}<br>L266 @media(max-width:760px) {min-width:0; width:100%} | — |
| `.docker-status` | L140 base {margin:12px 0; color:var(--sub); font-size:13px; overflow-wrap:anywhere}<br>L169 base {box-sizing:border-box; width:100%; min-width:0; max-width:100%}<br>L252 base {padding:10px 12px; border-radius:9px; background:#f0f5ff; color:#35558e; border:1px solid #dce7ff; font-size:12px} | — |
| `.docker-table-wrap .el-table` | L142 base {min-width:720px}<br>L184 base {width:720px!important; min-width:720px; max-width:none} | — |
| `.docker-output` | L143 base {max-height:55vh; overflow:auto; white-space:pre-wrap; overflow-wrap:anywhere; font-size:12px; background:#101828; color:#e5edf8; padding:14px; border-radius:10px}<br>L256 base {border:1px solid #27364c; line-height:1.7; tab-size:2} | — |
| `.docker-controls .el-button` | L153 @media(max-width:760px) {width:100%; margin:0}<br>L203 @media(max-width:760px) {box-sizing:border-box; width:100%; max-width:100%; margin-left:0} | — |
| `#app` | L160 base {width:100%; max-width:100%; min-width:0}<br>L163 base {min-height:100dvh; overflow-x:clip}<br>L278 base {min-width:0; max-width:100%}<br>L438 @media (max-width: 760px) {height:auto; min-height:100%; overflow-x:hidden; overflow-y:auto} | — |
| `.remote-mihomo-table-wrap` | L221 @media(max-width:760px) {max-width:calc(100vw - 56px)}<br>L270 base {width:100%; max-width:100%; overflow-x:auto; border:1px solid var(--border); border-radius:10px; background:#fff; -webkit-overflow-scrolling:touch; overscroll-behavior-x:contain}<br>L639 base {border-radius:12px; border-color:#e6ebf3; box-shadow:0 3px 12px rgba(16,24,40,.025)} | L32 base {border-color:var(--border); border-radius:10px} |
| `.topbar-status` | L230 base {display:flex; align-items:center; gap:8px; color:#667085; font-size:12px; font-weight:650}<br>L263 @media(max-width:760px) {font-size:11px; gap:7px} | L13 base {font-size:12px; color:#718096} |
| `.admin-menu-trigger` | L232 base {display:flex; align-items:center; justify-content:center; gap:5px; padding:4px 7px 4px 4px; border:1px solid #e4e9f2; border-radius:12px; background:#fff; color:#172033; cursor:pointer; text-align:left; transition:border-color .15s,box-shadow .15s}<br>L234 @media(max-width:760px) {padding:3px 5px 3px 3px; border-radius:10px}<br>L264 @media(max-width:760px) {gap:7px; padding-right:7px} | L14 base {border:0; background:#f6f8fb; border-radius:10px; padding:4px} |
| `.admin-user-text` | L233 base {display:none!important}<br>L237 base {display:flex; flex-direction:column; line-height:1.3; min-width:0} | — |
| `.admin-chevron` | L233 base {font-size:12px; margin-left:0}<br>L237 base {color:#667085; font-size:14px; margin-left:2px} | L15 base {font-size:12px} |
| `.admin-user-text strong` | L237 base {font-size:13px}<br>L264 @media(max-width:760px) {max-width:100px; overflow:hidden; text-overflow:ellipsis} | — |
| `.el-dropdown-menu__item` | L257 base {min-height:38px; font-size:13px}<br>L731 base {white-space:nowrap} | — |
| `.remote-mihomo-table th` | L270 base {padding:12px 13px; text-align:left; white-space:nowrap; border-bottom:1px solid var(--border); vertical-align:middle}<br>L270 base {position:sticky; top:0; background:#f7f9fd; color:var(--sub); font-size:11px; font-weight:750; z-index:1}<br>L640 base {padding-top:13px; padding-bottom:13px; background:#f7f9fc; color:#667085} | L32 base {background:#f7f9fc; color:#8290a4} |
| `.remote-mihomo-table td` | L270 base {padding:12px 13px; text-align:left; white-space:nowrap; border-bottom:1px solid var(--border); vertical-align:middle}<br>L641 base {font-variant-numeric:tabular-nums} | — |
| `.instance-panel .instance-list` | L296 base {display:grid; grid-template-columns:repeat(2, minmax(0, 1fr)); gap:12px}<br>L337 @media (max-width: 760px) {grid-template-columns:minmax(0, 1fr)}<br>L959 @media (min-width: 1500px) {grid-template-columns:repeat(3, minmax(0, 1fr)); gap:18px}<br>L963 @media (max-width: 1050px) {grid-template-columns:minmax(0, 1fr)} | — |
| `.instance-panel .instance-row` | L301 base {position:relative; min-width:0; height:auto; transform:none}<br>L340 @media (max-width: 760px) {min-width:0; max-width:100%} | — |
| `.instance-panel .subsection-heading` | L350 @media (max-width: 760px) {display:flex; flex-wrap:wrap; align-items:center; gap:8px}<br>L845 base {margin-top:22px; padding-bottom:10px; border-bottom:1px solid var(--border, #e7ebf2)} | L110 base {display:flex; align-items:center; justify-content:space-between; gap:12px; margin:18px 0 10px} |
| `.docker-panel` | L384 base {display:block; position:relative; width:100%; min-width:0; height:auto; overflow:visible; margin-top:16px}<br>L410 @media (max-width: 760px) {width:100%; min-width:0; max-width:100%; margin-top:14px; padding:15px}<br>L455 @media (max-width: 760px) {position:relative; display:block; height:auto; flex:none; transform:none} | — |
| `.docker-panel .docker-table-wrap` | L393 base {display:block; position:relative; width:100%; min-width:0; max-width:100%; height:auto; overflow-x:auto; overflow-y:hidden; -webkit-overflow-scrolling:touch}<br>L471 base {width:100%; min-width:0; max-width:100%; overflow-x:auto; overflow-y:hidden; -webkit-overflow-scrolling:touch} | — |
| `.stat-total` | L633 base {font-size:.58em; font-weight:650; color:#98a2b3; letter-spacing:0}<br>L648 @media(max-width:760px) {font-size:.62em} | L22 base {color:#a0aabc; font-size:17px; font-weight:600} |
| `.dashboard-section-title` | L635 base {align-items:center}<br>L649 @media(max-width:760px) {align-items:flex-start; gap:10px} | — |
| `.dashboard-section-title strong` | L637 base {font-size:15px; font-weight:800; color:#172033}<br>L650 @media(max-width:760px) {font-size:14px} | — |
| `.dashboard-section-title small` | L638 base {font-size:12px; font-weight:450; color:#7b8799}<br>L651 @media(max-width:760px) {max-width:250px; font-size:11px; line-height:1.5} | — |
| `.remote-node-cards` | L642 base {display:none}<br>L653 @media(max-width:760px) {display:grid; grid-template-columns:minmax(0,1fr); gap:11px} | — |
| `.docker-bulk-toolbar` | L671 base {display:flex; justify-content:space-between; align-items:center; gap:12px; flex-wrap:wrap; margin:14px 0; padding:12px; border:1px solid #e4e9f2; border-radius:12px; background:#f8faff}<br>L671 @media(max-width:760px) {align-items:stretch; flex-direction:column} | — |
| `.docker-bulk-buttons` | L671 base {display:flex; flex-wrap:wrap; gap:7px}<br>L671 @media(max-width:760px) {display:grid; grid-template-columns:repeat(2,minmax(0,1fr))} | — |
| `.container-nav-trigger` | L708 base {display:inline-flex; align-items:center; gap:8px; height:42px; padding:0 13px; border:0; border-radius:8px; background:transparent; color:#aab6c9; font:inherit; font-weight:550; white-space:nowrap; cursor:pointer}<br>L733 @media (max-width: 760px) {height:42px; padding:0 13px} | — |
| `.instance-summary` | L738 base {margin-top:8px; padding:10px 12px; border:1px solid var(--border); border-radius:9px; background:var(--surface-soft, var(--surface)); color:var(--text); font-size:12px; line-height:1.55; overflow-wrap:anywhere}<br>L1213 base {display:flex; align-items:center; justify-content:space-between; gap:8px; flex-wrap:wrap} | L115 base {min-width:0} |
| `.instance-summary-primary` | L749 base {display:flex; flex-wrap:wrap; align-items:center; gap:6px 14px}<br>L756 base {color:var(--sub)} | — |
| `.instance-summary-mihomo.is-running` | L759 base {color:#16a36a}<br>L810 base {color:#15803d} | — |
| `.instance-summary-mihomo.is-stopped` | L760 base {color:#d97706}<br>L811 base {color:#b91c1c} | — |
| `.instance-summary-error` | L766 base {flex-basis:100%; color:#b91c1c; overflow-wrap:anywhere}<br>L1217 base {align-items:stretch} | L129 base {grid-column:1/-1; color:#b45359; font-size:11px; line-height:1.55} |
| `.instance-detail-item` | L779 base {display:grid; grid-template-columns:minmax(105px, .65fr) minmax(0, 1.35fr); gap:8px; font-size:12px; overflow-wrap:anywhere}<br>L785 @media (max-width: 600px) {grid-template-columns:1fr; gap:2px} | — |
| `.instance-detail-note.is-error` | L782 base {color:#dc2626}<br>L821 base {padding:7px 9px; border-radius:7px; background:#fef2f2; color:#b91c1c} | — |
| `.instance-panel .docker-controls` | L850 base {display:grid; grid-template-columns:minmax(260px, 1fr) minmax(160px, 220px); gap:12px; max-width:760px}<br>L1039 @media (max-width: 760px) {grid-template-columns:minmax(0, 1fr); max-width:none; gap:9px} | L111 base {display:flex; align-items:center; gap:10px; flex-wrap:wrap} |
| `.instance-row .instance-main` | L877 base {display:flex; align-items:flex-start; justify-content:space-between; gap:12px; min-width:0}<br>L1003 base {display:grid; grid-template-columns:minmax(0, 1fr) auto; grid-template-areas:"identity statuses" "host host"; align-items:center; gap:10px 12px; min-width:0; margin:0; padding-bottom:12px; border-bottom:1px solid #edf1f7}<br>L1051 @media (max-width: 760px) {grid-template-columns:minmax(0, 1fr); grid-template-areas:"identity" "statuses" "host"; align-items:start; gap:9px; padding-bottom:11px} | — |
| `.instance-row .agent-code` | L884 base {min-width:0; font-size:15px; line-height:1.45; font-weight:750; letter-spacing:-.015em; overflow-wrap:anywhere}<br>L1046 @media (max-width: 760px) {font-size:13px} | — |
| `.instance-row .instance-summary` | L899 base {margin-top:13px; padding:13px 14px; border-radius:11px; background:rgba(247, 249, 252, .82)}<br>L972 base {margin-top:9px; padding:10px 12px; border-radius:9px}<br>L990 @media (max-width: 760px) {margin-top:8px; padding:9px 10px}<br>L1047 @media (max-width: 760px) {padding:11px} | — |
| `.instance-row .instance-summary-primary` | L905 base {gap:5px 16px}<br>L991 @media (max-width: 760px) {gap:4px 10px} | — |
| `.instance-row .instance-summary-secondary` | L908 base {align-items:center; justify-content:flex-start; gap:8px 18px; margin-top:9px}<br>L973 base {margin-top:6px; gap:6px 14px}<br>L992 @media (max-width: 760px) {gap:5px; margin-top:6px}<br>L1048 @media (max-width: 760px) {align-items:flex-start; flex-direction:column; gap:5px}<br>L1106 base {gap:7px 15px} | — |
| `.instance-row .instance-summary-updated` | L914 base {margin-top:9px; font-size:11px}<br>L974 base {margin-top:5px; font-size:10px}<br>L993 @media (max-width: 760px) {margin-top:4px} | — |
| `.instance-row .instance-details` | L918 base {margin-top:10px; border-radius:10px; background:var(--surface, #fff)}<br>L975 base {margin-top:8px} | — |
| `.instance-row .instance-details > summary` | L923 base {padding:10px 12px; display:flex; align-items:center; gap:8px; color:var(--primary, #3678d4)}<br>L976 base {padding:8px 11px} | — |
| `.instance-row .instance-details-content` | L933 base {padding:13px; gap:11px}<br>L977 base {padding:10px 11px; gap:8px} | — |
| `.instance-row .instance-detail-item` | L937 base {grid-template-columns:minmax(105px, .55fr) minmax(0, 1.45fr); gap:12px; line-height:1.55}<br>L978 base {gap:8px; font-size:12px; line-height:1.45} | — |
| `.instance-row .instance-actions` | L942 base {display:flex; flex-wrap:wrap; gap:8px; margin-top:14px; padding-top:14px; border-top:1px solid var(--border, #e8edf4)}<br>L980 base {gap:7px; margin-top:10px; padding-top:10px}<br>L994 @media (max-width: 760px) {gap:7px; margin-top:9px; padding-top:9px}<br>L1049 @media (max-width: 760px) {display:grid; grid-template-columns:repeat(2, minmax(0, 1fr)); gap:8px} | — |
| `.instance-identity` | L1014 base {grid-area:identity; min-width:0}<br>L1213 base {display:flex; align-items:center; justify-content:space-between; gap:8px; flex-wrap:wrap} | — |
| `.instance-identity-top` | L1015 base {display:flex; align-items:center; flex-wrap:wrap; gap:8px 10px; min-width:0}<br>L1213 base {display:flex; align-items:center; justify-content:space-between; gap:8px; flex-wrap:wrap}<br>L1213 base {display:flex; align-items:center; justify-content:space-between; gap:8px; flex-wrap:wrap} | L116 base {display:flex; align-items:center; gap:10px; flex-wrap:wrap} |
| `.instance-row .instance-copy-button.el-button` | L1017 base {height:29px; margin:0; padding:0 10px; border-radius:8px; font-size:11px}<br>L1066 @media (max-width: 380px) {height:27px; padding:0 8px}<br>L1071 base {min-height:30px; padding:0 11px; font-size:11px; font-weight:650}<br>L1115 @media (max-width: 760px) {padding:0 9px} | — |
| `.instance-statuses` | L1018 base {grid-area:statuses; display:flex; align-items:center; justify-content:flex-end; flex-wrap:wrap; gap:6px; min-width:0}<br>L1213 base {display:flex; align-items:center; justify-content:space-between; gap:8px; flex-wrap:wrap}<br>L1216 base {display:flex; align-items:center; gap:7px; flex-wrap:wrap}<br>L1228 @media(max-width:600px) {gap:6px} | L118 base {display:flex; gap:6px; flex-wrap:wrap; margin:10px 0} |
| `.instance-row .instance-host-system` | L1020 base {grid-area:host; display:flex; align-items:baseline; flex-wrap:wrap; gap:4px 10px; min-width:0; padding:8px 10px; border:1px solid #edf1f7; border-radius:9px; background:#f8fafc; color:var(--sub); font-size:12px; line-height:1.5; overflow-wrap:anywhere}<br>L1060 @media (max-width: 760px) {padding:8px 9px; font-size:11px} | — |
| `.instance-row .instance-host-system strong` | L1037 base {min-width:0; color:var(--text); font-size:12px; font-weight:650; overflow-wrap:anywhere}<br>L1061 @media (max-width: 760px) {font-size:11px} | — |
| `.instance-row .instance-mihomo-status` | L1072 base {display:grid; gap:8px; min-width:0; margin-top:9px; padding:10px 12px; border:1px solid #e6ebf3; border-radius:10px; background:#fff}<br>L1108 @media (max-width: 760px) {margin-top:8px; padding:9px 10px} | — |
| `.instance-row .instance-mihomo-runtime` | L1082 base {display:flex; align-items:center; flex-wrap:wrap; gap:7px 12px; min-width:0}<br>L1109 @media (max-width: 760px) {gap:6px 9px} | — |
| `.instance-row .instance-mihomo-label` | L1089 base {color:var(--text); font-size:12px; font-weight:750}<br>L1110 @media (max-width: 760px) {font-size:11px} | — |
| `.instance-row .instance-summary-mihomo` | L1090 base {font-size:12px; font-weight:750}<br>L1111 @media (max-width: 760px) {font-size:11px} | — |
| `.instance-row .instance-mihomo-version` | L1091 base {color:var(--text); font-size:12px; font-weight:700; font-variant-numeric:tabular-nums}<br>L1111 @media (max-width: 760px) {font-size:11px} | — |
| `.instance-row .instance-update-row` | L1093 base {display:flex; align-items:flex-start; flex-wrap:wrap; gap:5px 10px; padding-top:8px; border-top:1px solid #edf1f6; min-width:0; font-size:11px; line-height:1.55}<br>L1113 @media (max-width: 760px) {gap:4px 8px} | — |
| `.instance-row .instance-summary-update` | L1105 base {min-width:0; flex:1 1 180px; overflow-wrap:anywhere}<br>L1114 @media (max-width: 760px) {flex-basis:100%} | — |
| `.dashboard-metric-section` | L1142 base {min-width:0; margin:0 0 20px}<br>L1149 @media(max-width:760px) {margin-bottom:15px} | L19 base {margin-bottom:22px}<br>L35 @media(max-width:760px) {margin-bottom:17px} |
| `.dashboard-metric-heading` | L1143 base {margin:0 0 10px; color:#475467; font-size:12px; font-weight:750; letter-spacing:.04em}<br>L1150 @media(max-width:760px) {margin-bottom:8px} | L19 base {margin:0 0 11px; color:#78869b; font-size:11px; font-weight:750; letter-spacing:.04em} |
| `.dashboard-metric-grid` | L1144 base {grid-template-columns:repeat(3,minmax(0,1fr)); margin-bottom:0}<br>L1147 @media(max-width:1100px) {grid-template-columns:repeat(2,minmax(0,1fr))}<br>L1151 @media(max-width:760px) {gap:10px}<br>L1153 @media(max-width:380px) {grid-template-columns:minmax(0,1fr)} | — |
| `.proxy-bulk-controls` | L1158 base {min-width:0} | L75 base {display:flex; align-items:center; gap:10px; padding:12px 14px; border:1px solid var(--theme-border,var(--border)); border-radius:12px; background:var(--theme-muted,#f8f9fc)}<br>L100 @media(max-width:760px) {align-items:stretch; gap:8px; padding:10px} |
| `.proxy-mobile-actions .el-button` | L1163 base {min-height:36px; min-width:72px}<br>L1170 @media(max-width:760px) {flex:1; min-height:40px} | L95 base {flex:1; margin:0} |
| `.proxy-editor-dialog .el-dialog__body` | L1176 base {max-height:min(72vh,720px); overflow-y:auto; overscroll-behavior:contain}<br>L1194 @media(max-width:600px) {max-height:calc(100dvh - 190px); padding:14px 16px} | L96 base {padding-top:12px} |
| `.proxy-import-dialog .el-dialog__body` | L1176 base {max-height:min(72vh,720px); overflow-y:auto; overscroll-behavior:contain}<br>L1194 @media(max-width:600px) {max-height:calc(100dvh - 190px); padding:14px 16px} | L96 base {padding-top:12px} |
| `.proxy-editor-form .el-form-item` | L1178 base {margin-bottom:18px}<br>L1196 @media(max-width:600px) {display:block; margin-bottom:16px} | L97 base {margin-bottom:18px} |
| `.proxy-editor-form .el-form-item__label` | L1179 base {color:#475467; font-weight:650}<br>L1197 @media(max-width:600px) {display:block; float:none; width:100%!important; height:auto; line-height:1.5; text-align:left; padding:0 0 6px} | — |
| `.proxy-editor-form .el-form-item__content` | L1180 base {min-width:0; flex-wrap:wrap}<br>L1198 @media(max-width:600px) {margin-left:0!important; display:block} | — |
| `.proxy-import-file` | L1187 base {display:block; box-sizing:border-box; width:100%; max-width:100%; padding:10px; border:1px dashed var(--border); border-radius:9px; background:var(--surface-muted); color:var(--text)}<br>L1207 @media(max-width:600px) {font-size:12px} | — |
| `.proxy-editor-dialog .el-dialog__footer` | L1189 base {display:flex; justify-content:flex-end; gap:8px; flex-wrap:wrap}<br>L1202 @media(max-width:600px) {display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); padding:12px 16px 16px} | — |
| `.proxy-import-dialog .el-dialog__footer` | L1189 base {display:flex; justify-content:flex-end; gap:8px; flex-wrap:wrap}<br>L1202 @media(max-width:600px) {display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); padding:12px 16px 16px} | — |
| `.machine-proxy-mode` | L1213 base {display:flex; align-items:center; justify-content:space-between; gap:8px; flex-wrap:wrap}<br>L1222 base {align-items:center; min-width:0}<br>L1231 @media(max-width:600px) {display:grid!important; grid-template-columns:minmax(0,1fr); gap:9px!important} | — |
| `.machine-proxy-mode>.el-select` | L1223 base {min-width:0; max-width:100%}<br>L1232 @media(max-width:600px) {width:100%!important} | — |
| `.config-node-selector` | L1238 base {flex:1 1 260px; min-width:0; max-width:100%}<br>L1246 @media(max-width:600px) {display:grid!important; grid-template-columns:minmax(0,1fr); gap:9px!important} | L130 base {padding:12px; border:1px solid var(--theme-border,var(--border)); border-radius:11px; background:var(--theme-muted,#f8f9fc)} |
| `.node-config-toolbar` | L1238 base {flex:1 1 260px; min-width:0; max-width:100%}<br>L1249 @media(max-width:600px) {align-items:stretch!important} | L140 base {padding:10px 0} |
| `.config-network-grid` | L1238 base {flex:1 1 260px; min-width:0; max-width:100%}<br>L1251 @media(max-width:600px) {grid-template-columns:minmax(0,1fr)!important} | — |
| `.node-config-actions` | L1238 base {flex:1 1 260px; min-width:0; max-width:100%}<br>L1253 @media(max-width:600px) {display:grid!important; grid-template-columns:minmax(0,1fr); gap:9px!important} | L140 base {padding:10px 0} |
| `.config-node-selector>.el-select` | L1238 base {flex:1 1 260px; min-width:0; max-width:100%}<br>L1247 @media(max-width:600px) {width:100%; min-width:0} | — |
| `.config-network-grid>.card-panel` | L1241 base {min-width:0}<br>L1252 @media(max-width:600px) {padding:13px!important} | L131 base {border:1px solid var(--theme-border,var(--border)); border-radius:12px; background:var(--theme-muted,#f8f9fc)!important} |
| `.node-yaml-editor textarea` | L1242 base {min-height:360px}<br>L1242 base {min-height:360px}<br>L1255 @media(max-width:600px) {min-height:280px} | — |
| `.node-config-actions>.el-button` | L1243 base {min-width:0}<br>L1254 @media(max-width:600px) {width:100%; min-height:42px; margin:0!important; box-sizing:border-box; justify-self:stretch} | — |
| `.system-log-viewer` | L1260 base {max-width:100%; min-width:0; overscroll-behavior:contain; tab-size:2}<br>L1264 @media(max-width:600px) {max-height:45dvh!important; min-height:160px!important; padding:11px!important; font-size:11px!important} | L142 base {border:1px solid var(--theme-border,var(--border)); box-shadow:inset 0 1px 3px rgba(0,0,0,.12); font-family:ui-monospace,SFMono-Regular,Menlo,monospace; line-height:1.65} |
| `.backup-actions` | L1262 base {min-width:0; align-items:stretch}<br>L1265 @media(max-width:600px) {display:grid!important; grid-template-columns:minmax(0,1fr); gap:9px!important} | L143 base {padding:13px; border:1px solid var(--theme-border,var(--border)); border-radius:11px; background:var(--theme-muted,#f8f9fc)} |
| `.proxy-table-region` | L1289 base {max-width:100%; min-width:0; overflow-x:auto; overscroll-behavior-x:contain} | L83 base {overflow:auto; border:1px solid var(--theme-border,var(--border)); border-radius:12px; background:var(--theme-surface,#fff)}<br>L105 @media(max-width:760px) {border:0; background:transparent} |
| `.host-isolation-summary` | L1295 base {display:grid; grid-template-columns:repeat(4,minmax(0,1fr)); gap:12px; padding:14px 15px; background:var(--surface-muted); border:1px solid var(--border); border-radius:11px}<br>L1308 @media(max-width:680px) {grid-template-columns:repeat(2,minmax(0,1fr))} | — |
| `.host-isolation-preview` | L1301 base {display:flex; gap:18px; flex-wrap:wrap; padding:10px 2px; color:var(--sub); font-size:12px}<br>L1308 @media(max-width:680px) {gap:8px 14px} | — |
| `.host-isolation-audit-row` | L1305 base {display:grid; gap:3px; padding:10px 12px; border:1px solid var(--border); border-radius:9px; background:var(--surface-muted); font-size:12px}<br>L1308 @media(max-width:680px) {padding:9px} | — |
| `.instance-row .instance-host-identity` | L1319 base {display:flex; align-items:baseline; flex-wrap:wrap; gap:4px 9px; min-width:0; margin-top:7px; line-height:1.5}<br>L1343 @media (max-width: 760px) {gap:3px 7px} | — |
| `.instance-row .instance-host-identity strong` | L1334 base {min-width:0; color:var(--theme-text, var(--text)); font-size:13px; font-weight:700; overflow-wrap:anywhere}<br>L1344 @media (max-width: 760px) {font-size:12px} | — |
| `.mihomo-template-editor textarea` | L1353 base {width:100%; min-width:0}<br>L1354 base {min-height:420px; font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace; font-size:12px; line-height:1.65; tab-size:2; overflow-wrap:anywhere}<br>L1378 @media(max-width:680px) {min-height:300px} | — |
| `.template-summary-grid` | L1355 base {display:grid; grid-template-columns:repeat(3,minmax(0,1fr)); gap:10px; margin:4px 0 18px}<br>L1379 @media(max-width:680px) {gap:7px} | — |
| `.template-summary-grid>div` | L1356 base {display:flex; flex-direction:column; gap:5px; min-width:0; padding:12px; border:1px solid var(--border); border-radius:10px; background:var(--surface-muted)}<br>L1380 @media(max-width:680px) {padding:9px} | — |
| `.template-summary-grid strong` | L1357 base {font-size:18px; overflow-wrap:anywhere}<br>L1381 @media(max-width:680px) {font-size:16px} | — |
| `.template-action-row` | L1359 base {display:flex; align-items:center; gap:8px; flex-wrap:wrap; min-width:0}<br>L1382 @media(max-width:680px) {display:grid; grid-template-columns:minmax(0,1fr); gap:8px} | — |
| `.template-version-actions` | L1359 base {display:flex; align-items:center; gap:8px; flex-wrap:wrap; min-width:0}<br>L1385 @media(max-width:680px) {display:grid; grid-template-columns:minmax(0,1fr); width:100%} | — |
| `.template-node-toolbar` | L1359 base {display:flex; align-items:center; gap:8px; flex-wrap:wrap; min-width:0}<br>L1370 base {margin-bottom:12px}<br>L1388 @media(max-width:680px) {display:grid; grid-template-columns:minmax(0,1fr)} | — |
| `.template-action-row>.el-button` | L1360 base {margin:0}<br>L1383 @media(max-width:680px) {width:100%; min-height:40px} | — |
| `.template-version-row` | L1365 base {display:flex; align-items:center; justify-content:space-between; gap:14px; min-width:0; padding:13px; border:1px solid var(--border); border-radius:10px; background:var(--surface)}<br>L1384 @media(max-width:680px) {align-items:stretch; flex-direction:column; gap:10px} | — |
| `.template-node-row` | L1365 base {display:flex; align-items:center; justify-content:space-between; gap:14px; min-width:0; padding:13px; border:1px solid var(--border); border-radius:10px; background:var(--surface)}<br>L1384 @media(max-width:680px) {align-items:stretch; flex-direction:column; gap:10px} | — |
| `.template-version-main>small` | L1368 base {overflow-wrap:anywhere}<br>L1369 base {color:var(--sub); font-size:11px} | — |
| `.template-version-main>code` | L1368 base {overflow-wrap:anywhere}<br>L1369 base {color:var(--sub); font-size:11px} | — |
| `.template-node-toolbar>.el-select` | L1371 base {flex:1 1 260px; min-width:0; max-width:100%}<br>L1389 @media(max-width:680px) {width:100%} | — |
| `.template-node-select code` | L1373 base {overflow-wrap:anywhere}<br>L1374 base {color:var(--sub); font-size:11px} | — |
| `.template-node-meta` | L1376 base {display:flex; align-items:center; justify-content:flex-end; gap:9px; flex-wrap:wrap; color:var(--sub); font-size:12px; text-align:right}<br>L1387 @media(max-width:680px) {justify-content:flex-start; text-align:left} | — |
| `:root` | — | L2 base {--brand:#315fce; --brand-strong:#244cae; --brand-soft:#edf3ff; --bg:#f5f7fb; --surface:#fff; --surface-muted:#f8f9fc; --text:#172033; --sub:#738096; --border:#e7ebf2; --success:#16845b; --danger:#c84c55; --warning:#b7791f; --shadow:0 2px 10px rgba(24,39,75,.035); --radius:14px}<br>L41 base {color-scheme:light; --theme-bg:#f5f7fb; --theme-surface:#fff; --theme-muted:#f8f9fc; --theme-text:#172033; --theme-sub:#738096; --theme-border:#e7ebf2; --theme-brand:#315fce; --theme-brand-soft:#edf3ff; --theme-shadow:0 2px 10px rgba(24,39,75,.035)} |
| `.logo-mark` | — | L6 base {display:grid; place-items:center; width:38px; height:38px; flex:0 0 38px; border-radius:12px; background:#315fce; color:#fff; font-size:19px; font-weight:800; letter-spacing:-1px; box-shadow:0 4px 10px rgba(49,95,206,.16)}<br>L35 @media(max-width:760px) {width:31px; height:31px; flex-basis:31px; border-radius:9px; font-size:16px} |
| `.logo-copy strong` | — | L7 base {font-size:18px; line-height:1.2; letter-spacing:-.5px; color:#172033}<br>L35 @media(max-width:760px) {font-size:16px} |
| `.aside .el-menu-item .el-icon` | — | L9 base {width:18px; height:18px; font-size:17px; color:#8793a6}<br>L35 @media(max-width:760px) {font-size:15px} |
| `.aside-footer` | — | L11 base {display:flex; align-items:center; gap:8px; margin:auto 18px 18px; padding:12px 10px; border-top:1px solid var(--border); color:#8490a3; font-size:11px; font-weight:600}<br>L35 @media(max-width:760px) {display:none} |
| `.page-heading` | — | L16 base {display:flex; align-items:center; justify-content:space-between; gap:18px; margin:0 0 26px; padding:0 1px}<br>L35 @media(max-width:760px) {margin-bottom:20px} |
| `.page-heading h1` | — | L17 base {margin:0; color:#172033; font-size:25px; line-height:1.25; font-weight:750; letter-spacing:-.8px}<br>L35 @media(max-width:760px) {font-size:21px} |
| `.page-heading p` | — | L17 base {margin:7px 0 0; color:#8490a3; font-size:12px}<br>L36 @media(max-width:380px) {max-width:250px; line-height:1.5} |
| `.page-heading-mark` | — | L18 base {display:grid; place-items:center; width:44px; height:44px; border:1px solid #e4eaf4; border-radius:13px; background:#fff; color:#5275bd; font-size:20px}<br>L35 @media(max-width:760px) {width:38px; height:38px; border-radius:11px; font-size:18px} |
| `[data-s5m-theme] .stat-card` | — | L46 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)}<br>L238 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)} |
| `[data-s5m-theme] .card-panel` | — | L46 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)}<br>L238 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)} |
| `[data-s5m-theme] .agent-item` | — | L46 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)}<br>L238 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)} |
| `[data-s5m-theme] .instance-row` | — | L46 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)}<br>L238 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)} |
| `[data-s5m-theme] .page-heading-mark` | — | L46 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)}<br>L51 base {color:var(--theme-brand)} |
| `[data-s5m-theme] .el-textarea__inner` | — | L54 base {background:var(--theme-surface); box-shadow:0 0 0 1px var(--theme-border) inset!important; color:var(--theme-text)}<br>L55 base {color:var(--theme-text)} |
| `[data-s5m-theme] .el-dropdown-menu` | — | L56 base {background:var(--theme-surface); border-color:var(--theme-border); color:var(--theme-text)}<br>L177 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)} |
| `[data-s5m-theme] .el-table` | — | L57 base {--el-table-bg-color:var(--theme-surface); --el-table-tr-bg-color:var(--theme-surface); --el-table-header-bg-color:var(--theme-muted); --el-table-row-hover-bg-color:var(--theme-muted); --el-table-text-color:var(--theme-text); --el-table-header-text-color:var(--theme-sub); --el-table-border-color:var(--theme-border)}<br>L214 base {background:var(--theme-surface); color:var(--theme-text)} |
| `[data-s5m-theme="dark"] .login-wrap` | — | L59 base {background:radial-gradient(ellipse at 15% 10%,rgba(130,170,255,.12),transparent 38%),linear-gradient(145deg,#111827,#172235)}<br>L303 base {color:var(--theme-text)} |
| `[data-s5m-theme="dark"] .el-button--default` | — | L60 base {--el-button-bg-color:#263449; --el-button-text-color:#dce6f4; --el-button-border-color:#40516a; --el-button-hover-bg-color:#31435c; --el-button-hover-text-color:#fff}<br>L287 base {background:#263449; color:var(--theme-text); border-color:var(--theme-border)} |
| `.theme-menu-trigger` | — | L62 base {display:inline-flex; align-items:center; gap:8px; min-height:34px; padding:5px 10px; border:1px solid var(--theme-border,#e7ebf2); border-radius:9px; background:var(--theme-muted,#f8f9fc); color:var(--theme-text,#172033); font-family:inherit; font-size:12px; font-weight:600; cursor:pointer}<br>L69 @media(max-width:760px) {min-height:32px; padding:4px 7px; font-size:11px} |
| `.proxy-bulk-controls .section-hint` | — | L76 base {margin-right:auto; font-weight:600; color:var(--theme-text,var(--text))}<br>L101 @media(max-width:760px) {width:100%; margin:0} |
| `.instance-panel .docker-controls .el-input` | — | L112 base {flex:1; min-width:220px}<br>L154 @media(max-width:760px) {width:100%; min-width:0; max-width:none} |
| `[data-s5m-theme] .proxy-mobile-card` | — | L238 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)}<br>L315 @media(max-width:760px) {background:var(--theme-surface); border-color:var(--theme-border)} |
| `[data-s5m-theme] .config-node-selector` | — | L238 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)}<br>L253 base {background:var(--theme-muted)} |
| `[data-s5m-theme] .backup-actions` | — | L238 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)}<br>L253 base {background:var(--theme-muted)} |
| `[data-s5m-theme] .proxy-bulk-controls` | — | L238 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)}<br>L253 base {background:var(--theme-muted)} |
| `[data-s5m-theme] .instance-mihomo-status` | — | L238 base {background:var(--theme-surface); color:var(--theme-text); border-color:var(--theme-border)}<br>L253 base {background:var(--theme-muted)} |
| `.agent-workspace` | — | L322 base {display:grid; gap:16px; min-width:0}<br>L376 @media(max-width:760px) {gap:12px} |
| `.agent-workspace-toolbar` | — | L323 base {padding:20px 22px}<br>L377 @media(max-width:760px) {padding:14px} |
| `.agent-workspace-heading` | — | L324 base {display:flex; align-items:flex-start; justify-content:space-between; gap:16px}<br>L378 @media(max-width:760px) {align-items:flex-start} |
| `.agent-workspace-heading h2` | — | L325 base {margin:0; color:var(--theme-text,var(--text)); font-size:20px; font-weight:750; letter-spacing:-.35px}<br>L379 @media(max-width:760px) {font-size:18px} |
| `.agent-workspace-filters` | — | L327 base {display:flex; align-items:center; gap:10px; margin-top:18px}<br>L381 @media(max-width:760px) {display:grid; grid-template-columns:minmax(0,1fr) minmax(112px,.7fr); gap:8px; margin-top:14px} |
| `.agent-workspace-filters .el-input` | — | L328 base {max-width:420px; flex:1}<br>L382 @media(max-width:760px) {width:100%; max-width:none} |
| `.agent-workspace-filters .el-select` | — | L329 base {width:190px}<br>L382 @media(max-width:760px) {width:100%; max-width:none} |
| `.agent-workspace-count` | — | L330 base {color:var(--theme-sub,var(--sub)); font-size:11px; white-space:nowrap}<br>L383 @media(max-width:760px) {grid-column:1/-1} |
| `.agent-workspace-grid` | — | L331 base {display:grid; grid-template-columns:minmax(0,1.08fr) minmax(420px,.92fr); gap:16px; align-items:start; min-width:0}<br>L374 @media(max-width:1100px) {grid-template-columns:minmax(0,1fr)} |
| `.agent-list-panel` | — | L332 base {min-width:0; padding:18px}<br>L377 @media(max-width:760px) {padding:14px} |
| `.agent-detail-panel` | — | L332 base {min-width:0; padding:18px}<br>L377 @media(max-width:760px) {padding:14px} |
| `.agent-history-panel` | — | L332 base {min-width:0; padding:18px}<br>L370 base {padding-bottom:12px}<br>L377 @media(max-width:760px) {padding:14px} |
| `.agent-token-inline` | — | L332 base {min-width:0; padding:18px}<br>L377 @media(max-width:760px) {padding:14px} |
| `.agent-device-table` | — | L337 base {width:100%; border-collapse:separate; border-spacing:0; font-size:12px; text-align:left}<br>L384 @media(max-width:760px) {min-width:660px} |
| `.agent-history-table` | — | L337 base {width:100%; border-collapse:separate; border-spacing:0; font-size:12px; text-align:left}<br>L389 @media(max-width:760px) {min-width:560px} |
| `.agent-history-table td` | — | L339 base {padding:12px 9px; color:var(--theme-text,var(--text)); border-bottom:1px solid var(--theme-border,var(--border)); vertical-align:middle}<br>L371 base {font-size:11px} |
| `.agent-device-table tbody tr` | — | L340 base {cursor:pointer; transition:background .15s}<br>L392 @media(prefers-reduced-motion:reduce) {transition:none} |
| `.agent-device-table td small` | — | L343 base {display:block; max-width:160px; overflow:hidden; text-overflow:ellipsis; white-space:nowrap}<br>L344 base {margin-top:4px; color:var(--theme-sub,var(--sub)); font-size:10px} |
| `.agent-detail-block dl>div` | — | L359 base {display:grid; grid-template-columns:minmax(74px,.7fr) minmax(0,1.3fr); gap:8px}<br>L386 @media(max-width:760px) {grid-template-columns:minmax(90px,.55fr) minmax(0,1.45fr)} |
| `.agent-detail-error` | — | L363 base {display:grid; gap:9px; color:var(--theme-sub,var(--sub)); font-size:11px; line-height:1.6}<br>L364 base {color:#b42318} |
| `.agent-detail-actions` | — | L365 base {display:flex; flex-wrap:wrap; gap:7px; padding-top:14px; margin-top:14px; border-top:1px solid var(--theme-border,var(--border))}<br>L387 @media(max-width:760px) {display:grid; grid-template-columns:repeat(2,minmax(0,1fr))} |
| `.agent-history-empty` | — | L367 base {display:grid; justify-items:center; gap:8px; padding:42px 16px; color:var(--theme-sub,var(--sub)); font-size:12px; text-align:center}<br>L372 base {padding:20px} |
| `.agent-token-inline .token-create-row` | — | L373 base {display:flex; gap:10px; max-width:620px}<br>L390 @media(max-width:760px) {display:grid; grid-template-columns:minmax(0,1fr)} |
| `.agent-proxy-mode-panel` | — | L395 base {display:grid; grid-template-columns:minmax(130px,1fr) minmax(190px,240px) auto; align-items:center; gap:9px; padding:12px; margin-top:12px; border:1px solid var(--theme-border,var(--border)); border-radius:10px; background:var(--theme-muted,#f7f9fc)}<br>L401 @media(max-width:760px) {grid-template-columns:minmax(0,1fr)} |
| `.agent-proxy-mode-panel>div strong` | — | L396 base {display:block}<br>L397 base {font-size:11px; color:var(--theme-text,var(--text))} |
| `.agent-proxy-mode-panel>div span` | — | L396 base {display:block}<br>L398 base {margin-top:4px; color:var(--theme-sub,var(--sub)); font-size:10px; line-height:1.5} |
| `.agent-subscription-note` | — | L398 base {margin-top:4px; color:var(--theme-sub,var(--sub)); font-size:10px; line-height:1.5}<br>L400 base {margin:8px 0 0} |
| `.agent-device-select strong` | — | L405 base {display:block; max-width:160px; overflow:hidden; text-overflow:ellipsis; white-space:nowrap}<br>L406 base {font-weight:700} |
| `.agent-device-select small` | — | L405 base {display:block; max-width:160px; overflow:hidden; text-overflow:ellipsis; white-space:nowrap}<br>L407 base {margin-top:4px; color:var(--theme-sub,var(--sub)); font-size:10px} |
| `.agent-source-pool-assignments` | — | L411 base {display:grid; gap:8px; margin-top:10px}<br>L417 base {padding-top:10px; border-top:1px solid var(--theme-border,var(--border))} |
| `.agent-source-pool-row` | — | L412 base {display:flex; align-items:center; justify-content:space-between; gap:10px; padding:9px; border:1px solid var(--theme-border,var(--border)); border-radius:8px; min-width:0}<br>L418 @media(max-width:760px) {align-items:flex-start; flex-wrap:wrap} |
| `.agent-source-pool-row>div` | — | L413 base {display:grid; gap:4px; min-width:0}<br>L418 @media(max-width:760px) {width:100%} |
| `.agent-source-pool-create` | — | L416 base {display:grid; grid-template-columns:minmax(0,1fr) minmax(0,1.4fr) auto; gap:8px; margin-top:12px}<br>L418 @media(max-width:760px) {grid-template-columns:minmax(0,1fr)} |
| `.agent-source-proxy-assignment` | — | L420 base {display:grid; grid-template-columns:minmax(0,1.4fr) minmax(150px,1fr) minmax(150px,1fr); align-items:center}<br>L426 @media(max-width:760px) {grid-template-columns:minmax(0,1fr)} |
| `.agent-source-routing-actions` | — | L423 base {display:flex; flex-wrap:wrap; gap:8px; margin-top:12px}<br>L426 @media(max-width:760px) {display:grid; grid-template-columns:1fr 1fr} |

### 静态审计结论

- 选择器计数口径为拆分逗号组合选择器后的完整 selector 字符串；不同但语义重叠的选择器（如 `.main` 与 `.layout .main`）不会合并计数。媒体查询保留为独立命中，避免把不同 viewport 下的声明误当作同一规则。
- 本轮补齐的是静态 selector 命中索引，不代表完成 CSS specificity 全量计算、DOM 实际命中、层叠结果或视觉验证。对 `!important`、伪类/伪元素、`:is/:where/:not`、属性选择器、`:deep()` 等仍需结合实际 CSS 语义和浏览器 computed style 判断。
- 由于当前没有可用登录态浏览器/Performance trace，本轮仍不能确认管理后台加载慢的唯一根因，也没有基于猜测新增虚拟列表、缓存或改动 WebSocket。

### 本轮状态
- [x] 236 个重复 selector 项均已纳入静态索引（前 35 项高频详细表 + 本轮剩余项）。
- [ ] specificity/跨选择器语义重叠与真实 DOM 命中矩阵。
- [ ] 浏览器 computed-style、网络瀑布图、Performance trace、多设备规模实测。
- [ ] 用户明确授权后执行六页面表现层统一实现及同 SHA CI/浏览器回归。

**状态：重复 selector 项的静态逐规则索引已补齐；实际层叠、性能根因、视觉验收和产品代码实现仍未完成。**


## 第七轮集中批次：跨样式表同名选择器与属性覆盖风险矩阵（静态审计，2026-12-27）

### 代码基线
- `app.css` 6bd71576c40ff657e427b19a464921a11a21c8df；`admin-theme.css` 1c01a07d8ad0a90e205d4002de80ff093d751606；`index.html` 0be1dda7437bf796c15633b0a669f5cf614f28b2；`app.js` 9e24cc1eba224a2b06b546bffff0e24b239a42aa。
- 两份样式表精确同名 selector 项交集：110；存在跨文件同属性不同声明值的 selector：87；静态统计 `!important` 声明 79 条。
- CSS 加载顺序由 HTML 确认：Element Plus → `app.css` → `admin-theme.css`。因此在相同 origin、layer、specificity 且媒体条件同时成立时，后加载规则通常胜出；但 `!important`、specificity、cascade layer、inline style、媒体条件与自定义属性会改变结果。

### 跨文件属性值不同的同名 selector（前 80 项）
| Selector | Specificity (a,b,c) | 属性冲突 / app 行号 / theme 行号 |
|---|---:|---|
| `body` | 0,0,1 | background: app=var(--bg) / linear-gradient(135deg,#f4f7fc 0%,#eef3fa 100%); theme=var(--bg) / 3,4,85,160,162,278,438 / 3 |
| `.agent-code` | 0,1,0 | color: app=var(--brand); theme=var(--theme-text,var(--text))<br>font-size: app=13px; theme=14px<br>letter-spacing: app=.1px; theme=.01em / 6,37,168,245 / 117 |
| `.login-wrap` | 0,1,0 | background: app=radial-gradient(ellipse at 15% 10%,#dbeafe 0,transparent 42%),radial-gradient(ellipse at 90% 90%,#e0e7ff 0,transparent 40%),var(--bg) / radial-gradient(ellipse at 15% 10%,rgba(96,165,250,.30),transparent 38%),radial-gradient(ellipse at 90% 88%,rgba(129,140,248,.24),transparent 38%),linear-gradient(145deg,#101a2d,#172744 55%,#1c3154); theme=radial-gradient(ellipse at 15% 10%,rgba(49,95,206,.08),transparent 38%),linear-gradient(145deg,#f5f7fb,#edf1f8) / 7,110 / 33 |
| `.login-card` | 0,1,0 | background: app=rgba(255,255,255,.94) / rgba(255,255,255,.97); theme=#fff<br>border: app=1px solid rgba(255,255,255,.8) / 1px solid rgba(255,255,255,.75); theme=1px solid #e7ebf2<br>border-radius: app=22px / 24px / 20px; theme=18px<br>box-shadow: app=0 24px 70px rgba(15,23,42,.12) / 0 28px 90px rgba(0,0,0,.25); theme=0 14px 44px rgba(25,42,75,.08) / 8,82,111,145 / 33 |
| `.aside` | 0,1,0 | width: app=244px!important / 218px!important / 100%!important / 100% !important; theme=236px!important / 100%!important / 218px!important; important=7<br>flex: app=0 0 244px / 0 0 auto; theme=0 0 236px / 0 0 auto!important / 0 0 218px; important=1<br>background: app=#101827 / linear-gradient(180deg,#101a2d 0%,#172744 100%); theme=#fff<br>color: app=#fff; theme=var(--text)<br>border-right: app=1px solid #1f2937 / 0 / 1px solid #263653; theme=1px solid var(--border)<br>z-index: app=2; theme=3<br>border-bottom: app=1px solid #273449 / 1px solid #263653; theme=1px solid var(--border)<br>box-shadow: app=8px 0 28px rgba(16,24,40,.04) / 0 8px 24px rgba(16,24,40,.08); theme=none / 12,69,71,86,107,217,675 / 4,35,318 |
| `.logo` | 0,1,0 | padding: app=26px 22px 23px / 13px 16px / 13px 16px 10px; theme=24px 22px 22px / 12px 15px 9px<br>font-size: app=19px / 16px / 20px; theme=inherit<br>letter-spacing: app=-.5px / -.7px; theme=0<br>color: app=#fff; theme=var(--text)<br>border-bottom: app=1px solid rgba(255,255,255,.09) / 0; theme=1px solid var(--border) / 13,72,87,107 / 5,35 |
| `.logo:after` | 0,2,0 | content: app="CONTROL CENTER"; theme=none<br>display: app=block / none; theme=none / 14,72 / 5 |
| `.aside .el-menu` | 0,2,0 | padding: app=14px 10px / 0 8px 8px / 0 10px 10px; theme=18px 12px / 0 8px 8px<br>gap: app=4px; theme=3px / 15,73,682 / 8,35 |
| `.aside .el-menu-item` | 0,2,0 | height: app=46px / 42px; theme=44px / 40px<br>line-height: app=46px / 42px; theme=44px / 40px<br>margin: app=3px 0 / 0; theme=3px 0<br>border-radius: app=9px / 8px; theme=9px<br>color: app=#aab6c9; theme=#66748a<br>font-weight: app=550; theme=600<br>padding: app=0 13px!important; theme=0 13px!important / 0 11px!important; important=3<br>transition: app=background .18s ease,color .18s ease,transform .18s ease; theme=background .15s,color .15s / none!important; important=1 / 16,74,89 / 8,35,37 |
| `.aside .el-menu-item:hover` | 0,3,0 | background: app=#1d293b; theme=#f5f7fb<br>color: app=#fff; theme=#24334d<br>transform: app=translateX(2px); theme=none / 17,90 / 9 |
| `.aside .el-menu-item.is-active` | 0,3,0 | background: app=#243b60 / linear-gradient(90deg,rgba(67,122,245,.28),rgba(67,122,245,.10)); theme=#edf3ff<br>color: app=#fff; theme=#2e5bc2<br>box-shadow: app=inset 3px 0 #60a5fa / inset 0 -2px #60a5fa / inset 3px 0 #6ea5ff; theme=none / 18,75,91 / 10 |
| `.main` | 0,1,0 | flex: app=1; theme=1 1 auto<br>padding: app=26px clamp(16px,3vw,38px) / 16px 12px 28px / 14px 12px calc(28px + env(safe-area-inset-bottom)); theme=25px clamp(18px,3vw,42px) 42px / 14px 13px 28px / 19,76,92,107,164,218,282,323,449 / 12,35,35 |
| `.top-bar` | 0,1,0 | min-height: app=54px / 42px / 64px / 56px; theme=54px<br>gap: app=12px / 16px; theme=8px<br>margin: app=0 0 26px; theme=0 0 28px<br>padding: app=0 0 16px / 12px 16px / 10px 12px / 10px 14px / 8px 10px; theme=8px 12px 8px 16px / 7px 9px 7px 12px<br>margin-bottom: app=18px / 25px / 16px / 22px; theme=20px<br>background: app=rgba(255,255,255,.72) / rgba(255,255,255,.88); theme=#fff<br>border: app=1px solid rgba(228,233,242,.9) / 1px solid rgba(224,231,241,.95); theme=1px solid var(--border)<br>border-radius: app=14px / 11px / 16px / 13px; theme=12px / 10px<br>box-shadow: app=0 4px 18px rgba(16,24,40,.025) / 0 6px 22px rgba(16,24,40,.035); theme=none<br>backdrop-filter: app=blur(10px) / blur(12px); theme=none / 20,76,93,107,229,262 / 12,35,69 |
| `.top-bar span` | 0,1,1 | color: app=#475569!important; theme=inherit!important; important=2 / 21 / 13 |
| `.stat-card` | 0,1,0 | background: app=var(--surface); theme=#fff<br>border-radius: app=var(--radius) / 13px; theme=13px<br>box-shadow: app=var(--shadow) / 0 8px 26px rgba(20,35,65,.045); theme=var(--shadow)<br>padding: app=20px 21px / 15px / 22px / 14px 13px; theme=19px 20px / 14px<br>transition: app=transform .18s ease,box-shadow .18s ease; theme=border-color .16s,box-shadow .16s / none!important; important=1 / 23,24,77,94,95,645 / 20,20,35,37 |
| `.card-panel` | 0,1,0 | background: app=var(--surface); theme=#fff<br>border-radius: app=var(--radius); theme=13px<br>box-shadow: app=var(--shadow) / 0 8px 26px rgba(20,35,65,.045); theme=var(--shadow)<br>padding: app=22px / 15px / 24px / 13px; theme=21px / 15px<br>margin-bottom: app=20px / 14px; theme=18px / 23,28,78,94,100,107,157,219,282,332 / 20,23,35,37 |
| `.stat-card:hover` | 0,2,0 | transform: app=translateY(-2px); theme=none<br>box-shadow: app=0 12px 30px rgba(15,23,42,.07) / 0 13px 32px rgba(20,35,65,.07); theme=0 5px 16px rgba(24,39,75,.045)<br>border-color: app=#d6e2f7; theme=#dce4f1 / 25,97 / 21 |
| `.stat-title` | 0,1,0 | color: app=var(--sub); theme=#8290a4<br>font-size: app=12px / 11px; theme=11px<br>margin-bottom: app=14px / 10px / 8px; theme=12px / 26,77,98,646 / 21 |
| `.stat-value` | 0,1,0 | font-size: app=clamp(23px,2vw,30px) / 22px / clamp(19px,5.6vw,24px); theme=27px / 22px<br>font-weight: app=800; theme=750<br>letter-spacing: app=-.7px / -1px / -.6px; theme=-.8px / 27,77,99,647 / 22,35 |
| `.card-title` | 0,1,0 | margin-bottom: app=20px / 15px; theme=17px<br>padding-bottom: app=15px / 12px; theme=13px<br>border-bottom: app=1px solid var(--border); theme=1px solid #edf0f5<br>font-size: app=16px / 15px; theme=14px / 29,78,101,222 / 23 |
| `.status-badge` | 0,1,0 | font-size: app=11px; theme=10px<br>padding: app=3px 9px / 5px 10px; theme=4px 8px<br>border-radius: app=999px; theme=6px<br>margin-left: app=4px; theme=0 / 32,246 / 24 |
| `.status-online` | 0,1,0 | background: app=#dcfce7; theme=#eaf7f1<br>color: app=#166534; theme=#187b57 / 33 / 24 |
| `.status-offline` | 0,1,0 | background: app=#fee2e2; theme=#fff0f0<br>color: app=#991b1b; theme=#bd4d55 / 33 / 24 |
| `.agent-item` | 0,1,0 | background: app=var(--surface-muted); theme=#fff / 34 / 25 |
| `.agent-item:hover` | 0,2,0 | border-color: app=#bfdbfe; theme=#d6e0ef / 35 / 25 |
| `.el-button` | 0,1,0 | transition: app=background .16s,border-color .16s,transform .16s; theme=none!important; important=1 / 39,102 / 26,37 |
| `.el-button--primary` | 0,1,0 | --el-button-bg-color: app=var(--brand); theme=#315fce<br>--el-button-border-color: app=var(--brand); theme=#315fce<br>--el-button-hover-bg-color: app=var(--brand-strong); theme=#244cae<br>--el-button-hover-border-color: app=var(--brand-strong); theme=#244cae / 41,103 / 26 |
| `.el-input__wrapper` | 0,1,0 | box-shadow: app=0 0 0 1px #dbe3ee inset!important; theme=0 0 0 1px #e1e6ef inset!important; important=2<br>border-radius: app=9px!important; theme=8px!important; important=2 / 42 / 28 |
| `.el-textarea__inner` | 0,1,0 | box-shadow: app=0 0 0 1px #dbe3ee inset!important; theme=0 0 0 1px #e1e6ef inset!important; important=2<br>border-radius: app=9px!important; theme=8px!important; important=2 / 42 / 28 |
| `.el-select__wrapper` | 0,1,0 | box-shadow: app=0 0 0 1px #dbe3ee inset!important; theme=0 0 0 1px #e1e6ef inset!important; important=2<br>border-radius: app=9px!important; theme=8px!important; important=2 / 42 / 28 |
| `.el-input__wrapper.is-focus` | 0,2,0 | box-shadow: app=0 0 0 1px var(--brand) inset!important; theme=0 0 0 1px #7596dc inset!important; important=2 / 43 / 28 |
| `.el-textarea__inner:focus` | 0,2,0 | box-shadow: app=0 0 0 1px var(--brand) inset!important; theme=0 0 0 1px #7596dc inset!important; important=2 / 43 / 28 |
| `.el-select__wrapper.is-focused` | 0,2,0 | box-shadow: app=0 0 0 1px var(--brand) inset!important; theme=0 0 0 1px #7596dc inset!important; important=2 / 43 / 28 |
| `.el-dialog` | 0,1,0 | border-radius: app=16px; theme=14px<br>box-shadow: app=0 24px 80px rgba(16,24,40,.18); theme=0 18px 55px rgba(20,35,65,.14) / 44,80,106,371 / 29 |
| `.el-dialog__header` | 0,1,0 | padding: app=22px 24px 14px / 18px 16px 12px; theme=20px 22px 13px / 44,80 / 29 |
| `.el-dialog__body` | 0,1,0 | padding: app=22px 24px / 16px; theme=20px 22px / 44,80 / 29 |
| `.el-dialog__footer` | 0,1,0 | padding: app=14px 24px 22px / 12px 16px 16px; theme=13px 22px 19px / 44,80 / 29 |
| `.el-table` | 0,1,0 | --el-table-header-bg-color: app=#f8fafc; theme=#f7f9fc<br>--el-table-row-hover-bg-color: app=#f8fbff; theme=#f8faff<br>--el-table-border-color: app=var(--border); theme=#edf0f5 / 45 / 30 |
| `.el-table th.el-table__cell` | 0,2,1 | color: app=#64748b; theme=#78869b<br>font-size: app=12px; theme=11px<br>font-weight: app=750; theme=700<br>padding: app=12px 0; theme=11px 0 / 46,47,104 / 30,30 |
| `.el-table td.el-table__cell` | 0,2,1 | padding: app=12px 0; theme=11px 0 / 47 / 30 |
| `.group-tabs` | 0,1,0 | gap: app=8px / 7px; theme=7px / 6px<br>padding: app=2px 1px 12px; theme=4px 0 / 49,1156,1165 / 77,103 |
| `.group-tab` | 0,1,0 | min-height: app=40px / 42px; theme=36px / 34px / 32px<br>padding: app=7px 13px / 8px 12px; theme=7px 12px / 6px 9px<br>border-radius: app=8px; theme=8px / 9px<br>background: app=#f1f5f9; theme=#f4f6fa / var(--theme-muted,#f8f9fc)<br>color: app=#475569; theme=#65738a / var(--theme-sub,var(--sub))<br>font-size: app=12px; theme=12px / 11px<br>font-weight: app=650; theme=600<br>border: app=1px solid transparent; theme=1px solid var(--theme-border,var(--border))<br>transition: app=background .16s,border-color .16s,color .16s; theme=background .16s ease,border-color .16s ease,color .16s ease / none!important; important=1 / 50,1166 / 31,78,104,160 |
| `.group-tab.active` | 0,2,0 | background: app=var(--brand-soft); theme=#edf3ff / var(--theme-brand-soft,#edf3ff)<br>color: app=var(--brand-strong); theme=#315fce / var(--theme-brand,#315fce)<br>border-color: app=#bfdbfe; theme=#dce7fb / transparent / 51 / 31,80 |
| `.machine-tag` | 0,1,0 | background: app=#eef2ff; theme=#f0f3fa<br>color: app=#4338ca; theme=#52658a / 53 / 31 |
| `.proxy-mobile-card` | 0,1,0 | background: app=var(--surface); theme=var(--theme-surface,#fff)<br>border: app=1px solid var(--border); theme=1px solid var(--theme-border,var(--border))<br>padding: app=16px / 14px; theme=14px<br>box-shadow: app=var(--shadow); theme=var(--theme-shadow,none) / 54,79,1160,1167 / 89 |
| `.proxy-mobile-row` | 0,1,0 | display: app=flex; theme=grid<br>gap: app=10px / 8px; theme=12px / 55,1161,1168 / 90 |
| `.proxy-mobile-label` | 0,1,0 | color: app=var(--sub); theme=var(--theme-sub,var(--sub)) / 55,1169 / 92 |
| `.proxy-mobile-value` | 0,1,0 | color: app=var(--text); theme=var(--theme-text,var(--text)) / 55,1162 / 93 |
| `.proxy-mobile-actions` | 0,1,0 | margin-top: app=14px; theme=12px / 55 / 94 |
| `.import-note` | 0,1,0 | background: app=#eff6ff; theme=#f4f7fd<br>color: app=#1e40af; theme=#536783 / 57 / 31 |
| `.node-config-section` | 0,1,0 | border: app=1px solid var(--border); theme=1px solid var(--theme-border,var(--border))<br>border-radius: app=12px; theme=11px<br>background: app=var(--surface); theme=var(--theme-surface,#fff) / 61 / 133 |
| `.node-config-section>summary` | 0,1,1 | align-items: app=center; theme=center / flex-start<br>padding: app=14px 16px; theme=13px 15px / 62 / 134,155 |
| `.node-config-section>summary:after` | 0,2,1 | color: app=var(--sub); theme=var(--theme-brand,#315fce) / 64 / 136 |
| `.node-config-section>summary small` | 0,1,2 | color: app=var(--sub); theme=var(--theme-sub,var(--sub))<br>font-size: app=12px; theme=11px<br>font-weight: app=450; theme=400 / 66 / 138,156 |
| `.node-config-section-body` | 0,1,0 | padding: app=0 16px 16px; theme=0 14px 14px / 67 / 139 |
| `.logo:before` | 0,2,0 | content: app="S5"; theme=none<br>display: app=inline-grid; theme=none / 88,107 / 5 |
| `.card-panel:hover` | 0,2,0 | border-color: app=#d6e2f7; theme=#dce4f1<br>box-shadow: app=0 13px 32px rgba(20,35,65,.07); theme=0 5px 16px rgba(24,39,75,.045) / 97 / 21 |
| `.login-mark` | 0,1,0 | background: app=linear-gradient(145deg,#70a7ff,#356df3); theme=#315fce<br>box-shadow: app=0 10px 22px rgba(53,109,243,.28); theme=none / 113,157 / 33 |
| `.empty-state` | 0,1,0 | color: app=var(--sub); theme=#8793a6<br>background: app=#f8fafc; theme=#fafbfd / 131 / 31 |
| `.instance-list` | 0,1,0 | gap: app=12px / 14px / 16px; theme=12px / 132,151,166,241,282,856 / 113 |
| `.instance-row` | 0,1,0 | padding: app=15px / 17px / 14px / 18px / 19px / 13px / 11px; theme=17px 18px / 14px<br>background: app=#f8faff / #fff / linear-gradient(160deg, var(--surface, #fff) 0%, var(--surface-soft, #fbfcff) 100%); theme=#fff / var(--theme-surface,#fff)<br>border-color: app=#e3eaf5; theme=var(--border)<br>display: app=flex; theme=grid<br>gap: app=11px; theme=18px / 13px<br>border: app=1px solid #e5eaf3 / 1px solid var(--border, #e5eaf2); theme=1px solid var(--theme-border,var(--border))<br>border-radius: app=15px / 12px; theme=12px / 13px<br>box-shadow: app=0 4px 14px rgba(31,53,88,.035) / 0 3px 12px rgba(16, 24, 40, .035) / 0 2px 8px rgba(16,24,40,.025); theme=none / var(--theme-shadow,none)<br>transition: app=transform .16s,border-color .16s,box-shadow .16s / border-color .18s ease, box-shadow .18s ease, transform .18s ease / none; theme=none!important; important=1 / 133,242,265,862,960,970,989,1044,1130,1212 / 25,114,145,150,160 |
| `.instance-actions` | 0,1,0 | gap: app=7px / 8px; theme=7px<br>grid-template-columns: app=minmax(0,1fr) auto / minmax(0,1fr) minmax(0,1fr); theme=repeat(2,minmax(0,1fr)) / 136,248,265,1213,1217,1229 / 127,146,152 |
| `.instance-actions .el-button` | 0,2,0 | min-height: app=34px / 40px; theme=34px<br>width: app=100%; theme=100% / auto / 154,249,1221,1230 / 128,147,153 |
| `.remote-mihomo-table-wrap` | 0,1,0 | border-radius: app=10px / 12px; theme=10px<br>border-color: app=#e6ebf3; theme=var(--border) / 221,270,639 / 32 |
| `.topbar-status` | 0,1,0 | color: app=#667085; theme=#718096<br>font-size: app=12px / 11px; theme=12px / 230,263 / 13 |
| `.topbar-dot` | 0,1,0 | width: app=8px; theme=7px<br>height: app=8px; theme=7px<br>box-shadow: app=0 0 0 3px rgba(152,162,179,.16); theme=none / 231 / 13 |
| `.admin-menu-trigger` | 0,1,0 | padding: app=4px 7px 4px 4px / 3px 5px 3px 3px; theme=4px<br>border: app=1px solid #e4e9f2; theme=0<br>border-radius: app=12px / 10px; theme=10px<br>background: app=#fff; theme=#f6f8fb / 232,234,264 / 14 |
| `.admin-avatar` | 0,1,0 | width: app=34px / 30px / 36px / 32px; theme=32px<br>height: app=34px / 30px / 36px / 32px; theme=32px<br>border-radius: app=10px / 8px / 11px / 9px; theme=9px<br>background: app=linear-gradient(145deg,#6ca5ff,#356df3); theme=#eaf0fc<br>color: app=white; theme=#315fce / 233,234,236,264 / 15 |
| `.admin-chevron` | 0,1,0 | font-size: app=12px / 14px; theme=12px / 233,237 / 15 |
| `.admin-menu-trigger:hover` | 0,2,0 | box-shadow: app=0 0 0 3px rgba(53,109,243,.10); theme=0 0 0 3px rgba(49,95,206,.09) / 235 / 14 |
| `.admin-menu-trigger:focus-visible` | 0,2,0 | box-shadow: app=0 0 0 3px rgba(53,109,243,.10); theme=0 0 0 3px rgba(49,95,206,.09) / 235 / 14 |
| `.instance-row:hover` | 0,2,0 | transform: app=translateY(-2px) / translateY(-1px) / none; theme=none<br>border-color: app=#c6d7fa / #cbd7e8; theme=#d6e0ef<br>box-shadow: app=0 12px 24px rgba(31,53,88,.075) / 0 9px 24px rgba(16, 24, 40, .075) / 0 5px 14px rgba(16,24,40,.05); theme=0 4px 14px rgba(24,39,75,.04) / 243,872,971,1045,1131 / 25 |
| `.remote-mihomo-table th` | 0,1,1 | background: app=#f7f9fd / #f7f9fc; theme=#f7f9fc<br>color: app=var(--sub) / #667085; theme=#8290a4 / 270,270,640 / 32 |
| `.remote-mihomo-table tbody tr:hover` | 0,2,2 | background: app=#f8fbff; theme=#fafbfe / 270 / 32 |
| `.instance-panel .subsection-heading` | 0,2,0 | gap: app=8px; theme=12px / 350,845 / 110 |
| `.instance-panel .docker-controls .el-select` | 0,3,0 | max-width: app=100%; theme=none / 357 / 154 |
| `.stat-total` | 0,1,0 | font-size: app=.58em / .62em; theme=17px<br>font-weight: app=650; theme=600<br>color: app=#98a2b3; theme=#a0aabc / 633,648 / 22 |
| `.instance-summary-secondary` | 0,1,0 | display: app=flex; theme=grid<br>gap: app=6px 14px / 4px; theme=9px 14px / 749,757,784,1217 / 122,151 |
| `.instance-summary-error` | 0,1,0 | color: app=#b91c1c; theme=#b45359 / 766,1217 / 129 |
| `.instance-panel .docker-controls` | 0,2,0 | display: app=grid; theme=flex<br>gap: app=12px / 9px; theme=10px / 850,1039 / 111 |

### DOM 静态证据边界
- 对 110 个跨文件同名 selector，按 class token 在 `index.html` 和 `app.js` 中是否出现做了静态线索检查。该方法只能说明 token 文本存在，不能证明元素在目标页面实际渲染，也无法覆盖 Element Plus 组件内部 DOM、拼接 class、条件分支或运行时状态。
- 真实命中与 computed style 仍必须通过浏览器检查；静态 token 匹配不能代替 DOM 检查。

### 本轮结论
- 同名 selector 的属性差异已建立优先核查矩阵；不能简单按“后加载”删除 app.css 旧规则。需先判断两个规则的媒体查询是否交集、选择器 specificity 是否一致、属性是否同名、变量是否在主题根节点正确继承。
- P0 后续核查仍是 `.main/.layout/html/body/#app` 的视口滚动链；P1 是设备列表/卡片和操作区的断点交集；P1 主题层是侧栏、顶部栏、卡片、Element Plus 弹层/表格的语义变量覆盖。
- 没有可用浏览器会话和性能 trace，不能把加载慢归因于某一条 CSS 或 WebSocket；本轮没有修改 CSS/HTML/JS。

### 状态
- [x] 236 个重复 selector 静态索引。
- [x] 跨样式表同名 selector 及属性值差异矩阵。
- [ ] specificity 的复杂伪类/嵌套函数精确解析及媒体条件区间交集自动判定。
- [ ] 浏览器 computed-style / DOM 命中 / Performance trace / 网络瀑布图 / 设备规模实测。
- [ ] 用户明确授权后统一实施表现层调整并执行同 SHA CI。

**状态：静态级联风险矩阵已完成第一轮；最终层叠与性能验收仍待浏览器证据。**


## 第七轮补充：跨文件级联矩阵完整性与高优先级冲突摘要

- 重新按当前 dev 原始文件复核：app.css 6bd71576c40ff657e427b19a464921a11a21c8df、admin-theme.css 1c01a07d8ad0a90e205d4002de80ff093d751606；同名 selector 110 项，其中 87 项至少存在一个同名属性的不同声明值。全表冲突项均已在本轮静态分析中计数；下表记录差异属性最多的前 30 项供优先处理。
- Specificity 列为简单选择器的初步静态估算；复杂 :is/:not/:has、嵌套函数、伪元素、CSS nesting、级联层等需浏览器/标准解析器复核，不能把估算分数当最终裁决。

| Selector | 初步 specificity | 差异属性（app 值 → theme 值） | app 行 / theme 行 |
|---|---:|---|---|
| `.top-bar` | 0,1,0 | min-height: 54px / 42px / 64px / 56px → 54px<br>gap: 12px / 16px → 8px<br>margin: 0 0 26px → 0 0 28px<br>padding: 0 0 16px / 12px 16px / 10px 12px / 10px 14px / 8px 10px → 8px 12px 8px 16px / 7px 9px 7px 12px<br>margin-bottom: 18px / 25px / 16px / 22px → 20px<br>background: rgba(255,255,255,.72) / rgba(255,255,255,.88) → #fff<br>border: 1px solid rgba(228,233,242,.9) / 1px solid rgba(224,231,241,.95) → 1px solid var(--border)<br>border-radius: 14px / 11px / 16px / 13px → 12px / 10px<br>box-shadow: 0 4px 18px rgba(16,24,40,.025) / 0 6px 22px rgba(16,24,40,.035) → none<br>backdrop-filter: blur(10px) / blur(12px) → none | 20,76,93,107,229,262 / 12,35,69 |
| `.group-tab` | 0,1,0 | min-height: 40px / 42px → 36px / 34px / 32px<br>padding: 7px 13px / 8px 12px → 7px 12px / 6px 9px<br>border-radius: 8px → 8px / 9px<br>background: #f1f5f9 → #f4f6fa / var(--theme-muted,#f8f9fc)<br>color: #475569 → #65738a / var(--theme-sub,var(--sub))<br>font-size: 12px → 12px / 11px<br>font-weight: 650 → 600<br>border: 1px solid transparent → 1px solid var(--theme-border,var(--border))<br>transition: background .16s,border-color .16s,color .16s → background .16s ease,border-color .16s ease,color .16s ease / none!important | 50,1166 / 31,78,104,160 |
| `.instance-row` | 0,1,0 | padding: 15px / 17px / 14px / 18px / 19px / 13px / 11px → 17px 18px / 14px<br>background: #f8faff / #fff / linear-gradient(160deg, var(--surface, #fff) 0%, var(--surface-soft, #fbfcff) 100%) → #fff / var(--theme-surface,#fff)<br>border-color: #e3eaf5 → var(--border)<br>display: flex → grid<br>gap: 11px → 18px / 13px<br>border: 1px solid #e5eaf3 / 1px solid var(--border, #e5eaf2) → 1px solid var(--theme-border,var(--border))<br>border-radius: 15px / 12px → 12px / 13px<br>box-shadow: 0 4px 14px rgba(31,53,88,.035) / 0 3px 12px rgba(16, 24, 40, .035) / 0 2px 8px rgba(16,24,40,.025) → none / var(--theme-shadow,none)<br>transition: transform .16s,border-color .16s,box-shadow .16s / border-color .18s ease, box-shadow .18s ease, transform .18s ease / none → none!important | 133,242,265,862,960,970,989,1044,1130,1212 / 25,114,145,150,160 |
| `.aside` | 0,1,0 | width: 244px!important / 218px!important / 100%!important / 100% !important → 236px!important / 100%!important / 218px!important<br>flex: 0 0 244px / 0 0 auto → 0 0 236px / 0 0 auto!important / 0 0 218px<br>background: #101827 / linear-gradient(180deg,#101a2d 0%,#172744 100%) → #fff<br>color: #fff → var(--text)<br>border-right: 1px solid #1f2937 / 0 / 1px solid #263653 → 1px solid var(--border)<br>z-index: 2 → 3<br>border-bottom: 1px solid #273449 / 1px solid #263653 → 1px solid var(--border)<br>box-shadow: 8px 0 28px rgba(16,24,40,.04) / 0 8px 24px rgba(16,24,40,.08) → none | 12,69,71,86,107,217,675 / 4,35,318 |
| `.aside .el-menu-item` | 0,2,0 | height: 46px / 42px → 44px / 40px<br>line-height: 46px / 42px → 44px / 40px<br>margin: 3px 0 / 0 → 3px 0<br>border-radius: 9px / 8px → 9px<br>color: #aab6c9 → #66748a<br>font-weight: 550 → 600<br>padding: 0 13px!important → 0 13px!important / 0 11px!important<br>transition: background .18s ease,color .18s ease,transform .18s ease → background .15s,color .15s / none!important | 16,74,89 / 8,35,37 |
| `.logo` | 0,1,0 | padding: 26px 22px 23px / 13px 16px / 13px 16px 10px → 24px 22px 22px / 12px 15px 9px<br>font-size: 19px / 16px / 20px → inherit<br>letter-spacing: -.5px / -.7px → 0<br>color: #fff → var(--text)<br>border-bottom: 1px solid rgba(255,255,255,.09) / 0 → 1px solid var(--border) | 13,72,87,107 / 5,35 |
| `.stat-card` | 0,1,0 | background: var(--surface) → #fff<br>border-radius: var(--radius) / 13px → 13px<br>box-shadow: var(--shadow) / 0 8px 26px rgba(20,35,65,.045) → var(--shadow)<br>padding: 20px 21px / 15px / 22px / 14px 13px → 19px 20px / 14px<br>transition: transform .18s ease,box-shadow .18s ease → border-color .16s,box-shadow .16s / none!important | 23,24,77,94,95,645 / 20,35,37 |
| `.card-panel` | 0,1,0 | background: var(--surface) → #fff<br>border-radius: var(--radius) → 13px<br>box-shadow: var(--shadow) / 0 8px 26px rgba(20,35,65,.045) → var(--shadow)<br>padding: 22px / 15px / 24px / 13px → 21px / 15px<br>margin-bottom: 20px / 14px → 18px | 23,28,78,94,100,107,157,219,282,332 / 20,23,35,37 |
| `.admin-avatar` | 0,1,0 | width: 34px / 30px / 36px / 32px → 32px<br>height: 34px / 30px / 36px / 32px → 32px<br>border-radius: 10px / 8px / 11px / 9px → 9px<br>background: linear-gradient(145deg,#6ca5ff,#356df3) → #eaf0fc<br>color: white → #315fce | 233,234,236,264 / 15 |
| `.login-card` | 0,1,0 | background: rgba(255,255,255,.94) / rgba(255,255,255,.97) → #fff<br>border: 1px solid rgba(255,255,255,.8) / 1px solid rgba(255,255,255,.75) → 1px solid #e7ebf2<br>border-radius: 22px / 24px / 20px → 18px<br>box-shadow: 0 24px 70px rgba(15,23,42,.12) / 0 28px 90px rgba(0,0,0,.25) → 0 14px 44px rgba(25,42,75,.08) | 8,82,111,145 / 33 |
| `.card-title` | 0,1,0 | margin-bottom: 20px / 15px → 17px<br>padding-bottom: 15px / 12px → 13px<br>border-bottom: 1px solid var(--border) → 1px solid #edf0f5<br>font-size: 16px / 15px → 14px | 29,78,101,222 / 23 |
| `.status-badge` | 0,1,0 | font-size: 11px → 10px<br>padding: 3px 9px / 5px 10px → 4px 8px<br>border-radius: 999px → 6px<br>margin-left: 4px → 0 | 32,246 / 24 |
| `.el-button--primary` | 0,1,0 | --el-button-bg-color: var(--brand) → #315fce<br>--el-button-border-color: var(--brand) → #315fce<br>--el-button-hover-bg-color: var(--brand-strong) → #244cae<br>--el-button-hover-border-color: var(--brand-strong) → #244cae | 41,103 / 26 |
| `.el-table th.el-table__cell` | 0,2,1 | color: #64748b → #78869b<br>font-size: 12px → 11px<br>font-weight: 750 → 700<br>padding: 12px 0 → 11px 0 | 46,47,104 / 30 |
| `.proxy-mobile-card` | 0,1,0 | background: var(--surface) → var(--theme-surface,#fff)<br>border: 1px solid var(--border) → 1px solid var(--theme-border,var(--border))<br>padding: 16px / 14px → 14px<br>box-shadow: var(--shadow) → var(--theme-shadow,none) | 54,79,1160,1167 / 89 |
| `.admin-menu-trigger` | 0,1,0 | padding: 4px 7px 4px 4px / 3px 5px 3px 3px → 4px<br>border: 1px solid #e4e9f2 → 0<br>border-radius: 12px / 10px → 10px<br>background: #fff → #f6f8fb | 232,234,264 / 14 |
| `.agent-code` | 0,1,0 | color: var(--brand) → var(--theme-text,var(--text))<br>font-size: 13px → 14px<br>letter-spacing: .1px → .01em | 6,37,168,245 / 117 |
| `.aside .el-menu-item:hover` | 0,3,0 | background: #1d293b → #f5f7fb<br>color: #fff → #24334d<br>transform: translateX(2px) → none | 17,90 / 9 |
| `.aside .el-menu-item.is-active` | 0,3,0 | background: #243b60 / linear-gradient(90deg,rgba(67,122,245,.28),rgba(67,122,245,.10)) → #edf3ff<br>color: #fff → #2e5bc2<br>box-shadow: inset 3px 0 #60a5fa / inset 0 -2px #60a5fa / inset 3px 0 #6ea5ff → none | 18,75,91 / 10 |
| `.stat-card:hover` | 0,2,0 | transform: translateY(-2px) → none<br>box-shadow: 0 12px 30px rgba(15,23,42,.07) / 0 13px 32px rgba(20,35,65,.07) → 0 5px 16px rgba(24,39,75,.045)<br>border-color: #d6e2f7 → #dce4f1 | 25,97 / 21 |
| `.stat-title` | 0,1,0 | color: var(--sub) → #8290a4<br>font-size: 12px / 11px → 11px<br>margin-bottom: 14px / 10px / 8px → 12px | 26,77,98,646 / 21 |
| `.stat-value` | 0,1,0 | font-size: clamp(23px,2vw,30px) / 22px / clamp(19px,5.6vw,24px) → 27px / 22px<br>font-weight: 800 → 750<br>letter-spacing: -.7px / -1px / -.6px → -.8px | 27,77,99,647 / 22,35 |
| `.el-table` | 0,1,0 | --el-table-header-bg-color: #f8fafc → #f7f9fc<br>--el-table-row-hover-bg-color: #f8fbff → #f8faff<br>--el-table-border-color: var(--border) → #edf0f5 | 45 / 30 |
| `.group-tab.active` | 0,2,0 | background: var(--brand-soft) → #edf3ff / var(--theme-brand-soft,#edf3ff)<br>color: var(--brand-strong) → #315fce / var(--theme-brand,#315fce)<br>border-color: #bfdbfe → #dce7fb / transparent | 51 / 31,80 |
| `.node-config-section` | 0,1,0 | border: 1px solid var(--border) → 1px solid var(--theme-border,var(--border))<br>border-radius: 12px → 11px<br>background: var(--surface) → var(--theme-surface,#fff) | 61 / 133 |
| `.node-config-section>summary small` | 0,1,2 | color: var(--sub) → var(--theme-sub,var(--sub))<br>font-size: 12px → 11px<br>font-weight: 450 → 400 | 66 / 138,156 |
| `.topbar-dot` | 0,1,0 | width: 8px → 7px<br>height: 8px → 7px<br>box-shadow: 0 0 0 3px rgba(152,162,179,.16) → none | 231 / 13 |
| `.instance-row:hover` | 0,2,0 | transform: translateY(-2px) / translateY(-1px) / none → none<br>border-color: #c6d7fa / #cbd7e8 → #d6e0ef<br>box-shadow: 0 12px 24px rgba(31,53,88,.075) / 0 9px 24px rgba(16, 24, 40, .075) / 0 5px 14px rgba(16,24,40,.05) → 0 4px 14px rgba(24,39,75,.04) | 243,872,971,1045,1131 / 25 |
| `.stat-total` | 0,1,0 | font-size: .58em / .62em → 17px<br>font-weight: 650 → 600<br>color: #98a2b3 → #a0aabc | 633,648 / 22 |
| `.dashboard-metric-heading` | 0,1,0 | margin: 0 0 10px → 0 0 11px<br>color: #475467 → #78869b<br>font-size: 12px → 11px | 1143,1150 / 19 |

### 当前审计结论
- 两文件加载顺序是 app.css 在前、admin-theme.css 在后；但 87 个同名属性差异项不能直接视为 87 个实际冲突：需要按 specificity、!important、媒体条件是否重叠、状态/主题 scope 和 DOM 是否存在逐项裁定。
- 静态 class token 检查仅作为 DOM 线索，不把未在 HTML/JS 中直接出现的 token 判为死 CSS；Vue 动态 class、组件内部 DOM 和条件渲染都可能导致简单文本搜索漏报。
- 目前优先风险仍为：滚动链（body/#app/.layout/.main）、侧栏尺寸和导航状态、登录页主题、设备卡片和操作按钮、Element Plus 表格/弹层主题。真实 computed-style 尚未取得。
- 本轮仅增加静态级联风险台帐，没有改产品代码。

**状态：重复选择器全量静态索引和跨样式表同名属性差异矩阵已形成；真实 DOM 命中、最终 computed style、浏览器性能和六页面验收仍待完成。**


## 第六轮索引完整性校正

- 对第五轮（35 行）和第六轮（200 行）实际表格逐行去重后，与 CSS 当前解析的 236 个重复 selector 项进行集合差异复核，发现仍有 1 项未被两张表覆盖。该项补列如下，避免“全量索引”存在漏项。

| Selector | app.css 命中规则 | admin-theme.css 命中规则 |
|---|---|---|
| `.agent-detail-sections` | — | L355 base {display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:10px}<br>L374 @media(max-width:1100px) {grid-template-columns:repeat(2,minmax(0,1fr))}<br>L385 @media(max-width:760px) {grid-template-columns:minmax(0,1fr)} |

**校正后：35 + 200 + 1 = 236 个重复 selector 项，三张索引表覆盖完整。**


## 第八轮集中批次：本轮验证状态与环境阻塞记录（2026-12-27）

- 选择器完整性校正提交：`2696b14ea5eb8a6cade75f7a9cba63e0c2557911`；随后本轮状态记录最新提交为 `9fa0eab28e064bcea502ce29735ef6bdb870d29c`，文件 Blob：`80aa4a648b82dbc7c86f0450ab00feef316f26cb`。
- 最新静态 CSS 基线未变化：`app.css` `6bd71576c40ff657e427b19a464921a11a21c8df`；`admin-theme.css` `1c01a07d8ad0a90e205d4002de80ff093d751606`。索引集合校验为 236 行、236 个唯一 selector，无漏项。
- 跨样式表 exact selector 交集 110 项；其中 87 项至少有一个同名属性声明值不同。该 87 项是静态差异候选，不等同于浏览器最终冲突；需按媒体条件、specificity、important、theme scope 和实际 DOM 裁定。
- Installer Validation run `52113538787` 已结束，三个 Job（Agent runtime、PostgreSQL 17 test runner、native Server installer）全部 success。该运行对应较早提交 `f1a01d9f9b33948b49da54bb54f709ee347668f6`，不能代替本轮最新 docs SHA 的验证。
- 选择器完整性校正提交 `2696b14ea5eb8a6cade75f7a9cba63e0c2557911` 对应的 Installer Validation run `52114242589` 当前为 pending，尚未返回 Job 列表/结论；随后仅更新台帐的 `9fa0eab` 未发现对应新 Workflow。跟进时应以 `52114242589` 最终状态为准。
- 已尝试读取连接浏览器标签，但当前会话缺少 originating browser context（需在已连接扩展的浏览器上下文中打开 ChatGPT）；因此没有可用的管理后台登录态页面，无法采集 computed style、首屏网络瀑布图、Performance trace 或多视口实测。该项记为环境阻塞，不记为完成。
- dev 与 main 当前仍为分叉状态；与 main 的文件差异仍只有两个台帐文档：`docs/ADMIN_UI_REFACTOR_CN.md` 与 `docs/agent-control-plane-dns-resolution-and-egress-plan.md`。本轮未触碰产品代码，未合并 main。

### 最新剩余工作排序
1. P0：取得连接浏览器上下文和管理后台测试登录态，执行多视口、滚动、computed-style、网络瀑布图与 Performance trace。
2. P1：对 87 个跨样式表属性差异候选做媒体区间/specificity/important/theme scope 逐项裁定；当前矩阵是候选索引，不是最终冲突清单。
3. P1：用户明确授权后，按统一批次实施表现层 CSS/HTML 调整；当前不得修改产品代码。
4. P1：跟进 run `52114242589`，并确保后续产品代码改动在同一 head SHA 上完成完整 CI 与浏览器回归。
5. P2：执行 30/100/500/1000 台设备规模的前端事件与列表渲染容量测试。

**状态：静态 selector 全量索引与跨文件属性差异候选已完成；浏览器实测被浏览器上下文缺失阻塞，产品代码实现仍等待明确授权。**



## 第九轮集中跟进：CI 状态纠正与剩余任务收敛（2026-12-27）

### 本轮复核结果

- 当前 `dev` HEAD：`7810542de14fd02c834a38482b8294a9c3f84fb0`；本台帐 Blob SHA：`c653eb87fdc4bdee5e3391a534e09a32aaeb2ef5`。
- `main` HEAD：`798c3b169d0bbc998e13256cf2abef7283b4cb1f`。GitHub compare 当前显示 `dev` 与 `main` 为 diverged：dev ahead 18、behind 1；文件差异仅有 `docs/ADMIN_UI_REFACTOR_CN.md` 和 `docs/agent-control-plane-dns-resolution-and-egress-plan.md`。该差异为台帐文档，不包含产品代码。本轮不合并 main。
- 更正第八轮记录：Installer Validation run `52114242589` 并非仍在 pending，而是已结束且 conclusion 为 `cancelled`；其 head SHA 为 `2696b14ea5eb8a6cade75f7a9cba63e0c2557911`。run `52113811398` 同样为 `cancelled`，head SHA 为 `1eef39a666c51228b0fc9e4653b35d59c5d1b1aa`。两次运行均未提供可用于宣称 CI 通过的成功 Job 结果。
- Installer Validation run `52113538787` 的三个 Job 曾全部成功，但它对应较早 SHA `f1a01d9f9b33948b49da54bb54f709ee347668f6`，不能代表当前 dev HEAD 的 CI。
- 当前 dev HEAD `7810542de14fd02c834a38482b8294a9c3f84fb0` 没有查到对应的 Installer Validation workflow run。故当前结论是：**最新 dev SHA 的 CI 尚无通过证据**，不能写成“最新 CI 已通过”。
- CSS 源文件 SHA 仍是前轮记录的 `app.css` `6bd71576c40ff657e427b19a464921a11a21c8df` 与 `admin-theme.css` `1c01a07d8ad0a90e205d4002de80ff093d751606`；本轮没有修改这两份 CSS，也没有修改 HTML/JS 或后端业务代码。

### 剩余工作合并为四个工作包

1. **P0 浏览器实测（环境阻塞）**：需要可用的连接浏览器上下文和管理后台测试登录态。取得后一次性采集桌面/平板/手机视口、四主题、滚动容器、DOM 命中、computed style、首屏网络瀑布图和 Performance trace。当前缺少浏览器上下文，因此不能虚构测量值或认定性能根因。
2. **P1 CSS 候选裁定（静态分析可继续）**：对 87 个属性差异候选按媒体条件交集、specificity、!important、主题作用域及 DOM 存在性分组；先裁定 P0 滚动链，再处理侧栏/导航、设备卡片/操作区、表格/弹层主题。现有 236 项重复 selector 索引和 110 项跨文件交集不再重复清点。
3. **P1 产品代码实施（授权阻塞）**：用户尚未明确授权仓库 HTML/CSS/JS 改动，故只保留统一批量实施方案，不开始编辑产品代码、不创建产品代码 PR、不部署。获得授权后按六页面和四主题统一批次实施，避免逐条追加覆盖。
4. **P2 性能与回归验证**：在实现后执行 30/100/500/1000 台设备规模的事件/列表负载测试、已有静态契约与 JS 契约、构建及同一 head SHA 的 CI，再进行浏览器交互回归。当前尚无真实设备规模基准。

### 当前进度判定

- [x] 六页面/四主题预览方向确认。
- [x] 页面初始化、按需请求、请求合并、WebSocket 生命周期的首轮静态架构审阅。
- [x] 236 项重复 selector 索引及 110 项跨文件交集、87 项属性差异候选矩阵。
- [x] 校正两次未通过的 CI 运行状态为 cancelled，并区分旧 SHA 成功结果与当前 SHA。
- [ ] 87 项候选的媒体条件交集和复杂 specificity 的完整标准级裁定。
- [ ] 浏览器实测和真实性能基线。
- [ ] 用户授权后的统一产品代码实施。
- [ ] 实施后同 SHA CI、设备规模压测和六页面浏览器验收。

**本轮结论：台帐和 CI 状态已纠正；静态索引阶段完成，最终级联裁定、浏览器性能实测和产品代码实施仍未完成。当前不能给出有证据支持的整体完成百分比。**


## 第十轮集中批次：87 项 CSS 差异的解析器复核与媒体条件初筛（2026-12-27）

### 本轮复核基线

- CSS 文件未变化：`server/web/app.css` Blob `6bd71576c40ff657e427b19a464921a11a21c8df`；`server/web/admin-theme.css` Blob `1c01a07d8ad0a90e205d4002de80ff093d751606`。
- 本轮使用忽略注释、按括号/引号层级拆分 selector 列表和 declaration、递归处理嵌套 at-rule 的静态解析方式重新核对；不是浏览器 CSSOM，也不是完整 CSS 标准解析器。
- 跨文件同名 selector 仍为 110 项；其中至少有一个同名属性声明值不同的 selector **精确复核为 87 项**，与第七轮台帐数字一致，修正上一轮初版简化解析得到 85 项的临时偏差。
- 87 项候选涉及 414 组跨文件属性声明值差异配对（同一 selector/属性在多条规则中的声明会形成多组配对；不是 414 个独立缺陷）。
- 以媒体条件中的 min-width/max-width 作初筛，414 组中 410 组的宽度区间有交集，4 组宽度区间不相交。另有 7 组配对带有 prefers-color-scheme、orientation、pointer/hover、print/screen 等非宽度条件；因此“宽度交集”不代表所有媒体条件最终同时成立。
- 30 组差异配对至少一侧声明带有 `!important`。这会改变普通声明的覆盖判断，但仍须结合 selector specificity、来源顺序、级联层、主题祖先和媒体条件裁定。
- 上述数字是静态解析初筛结果；不能据此认定 410 组都是真实 DOM 冲突，也不能把 4 组宽度不相交直接判定为无风险。

### 高优先级差异簇

| 优先级 | Selector 簇 | 属性差异数量 | 主要核查方向 |
|---|---|---:|---|
| P0 | `.top-bar` | 10 | 顶部栏高度、间距、边框/阴影与窄屏布局 |
| P0 | `.aside`、`.aside .el-menu-item`、`.logo` | 8、8、5 | 侧栏宽度/定位、导航高度、菜单 active/hover、移动导航转换 |
| P0 | `.main`、`body` 及布局容器相关规则 | 继续结合 DOM 和视口核查 | 页面滚动归属、横向溢出、移动端高度 |
| P1 | `.instance-row`、`.instance-actions` | 9、3 | 设备卡片桌面/移动布局、操作按钮排列 |
| P1 | `.group-tab`、`.stat-card`、`.card-panel` | 9、5、5 | 四主题 token、卡片密度、hover/transition |
| P1 | Element Plus 表格、按钮、输入框和弹层选择器 | 分散于 87 项 | 主题变量覆盖、焦点态、表格/弹层对比度 |

注：表中数字是 selector 的不同属性名数量，不是缺陷数或可删除规则数。布局容器的实际优先级仍需从页面 DOM 与 computed style 验证。

### 本轮结论与下一批

- [x] 用处理嵌套括号/引号的 selector/declaration 拆分方式复核 87 项候选，消除上一轮 85/87 统计偏差。
- [x] 完成 414 组属性声明配对的宽度媒体条件初筛：410 组宽度区间相交、4 组不相交。
- [x] 标出 30 组含 `!important` 的差异配对，以及 7 组带非宽度媒体条件的配对，避免只按文件加载顺序推断。
- [ ] 对 87 项逐项精确解析完整媒体条件、级联层和 specificity；当前简易解析不负责 CSS nesting、复杂伪类 specificity、完整 supports/container 语义。
- [ ] 对实际页面 DOM 逐项确认命中关系、主题祖先、computed style 和断点效果。
- [ ] 浏览器 Performance trace、网络瀑布图和 30/100/500/1000 设备规模测试仍待可用测试环境。
- [ ] 用户明确授权后，按 P0→P1 批次统一整理产品 CSS/HTML；当前仍不修改产品代码。

**状态：87 项静态差异候选及媒体宽度初筛已复核；真实 DOM 层叠裁定、浏览器性能实测和产品代码实施尚未完成。**


## 第十一轮集中批次：级联胜出条件与疑似遗留选择器分类（2026-12-27）

### 审计文件基线

- `app.css`：`6bd71576c40ff657e427b19a464921a11a21c8df`
- `admin-theme.css`：`1c01a07d8ad0a90e205d4002de80ff093d751606`
- `index.html`：`0be1dda7437bf796c15633b0a669f5cf614f28b2`
- `app.js`：`9e24cc1eba224a2b06b546bffff0e24b239a42aa`
- HTML 引入顺序再次确认：Element Plus CSS → `/app.css` → `/admin-theme.css`。在同源、同重要性、同级联层且同一 selector 的情况下，两个文件中同名 selector 的 specificity 相同，后加载的主题文件按源码顺序胜出。此规则仍受媒体条件、`!important`、inline style 和其他更高优先级规则影响。

### 414 组差异配对的 !important 分类

| 配对类型 | 数量 |
|---|---:|
| 两侧均为 `!important` | 21 |
| 仅 app.css 为 `!important` | 0 |
| 仅 admin-theme.css 为 `!important` | 9 |
| 两侧均非 `!important` | 384 |
| 合计 | 414 |

- 410 组宽度媒体区间有交集，4 组无交集；这仍只是 min/max-width 初筛，不覆盖完整媒体特征组合。
- 对同一 selector 的 21 组双 important 配对，在两条规则都命中且同层/同源时，后加载的 admin-theme.css 胜出；9 组主题侧 important 配对优先于 app.css 普通声明。不能简单把全部 414 组当成 414 个需要修复的冲突。
- 本轮同一 selector 的 specificity 采用 selector 结构相同原则判等；没有用不完整的伪类解析器伪造标准 specificity 排名。跨 selector 竞争、复杂伪类函数、inline style 和 DOM 命中仍需浏览器 CSSOM 验证。

### 疑似遗留样式候选

- 对 87 个差异 selector 的类名，检索当前 `index.html` 与 `app.js` 的字面引用。
- 发现 15 个项目自定义类名在两份当前模板/脚本中未找到字面引用，主要集中于旧设备行/设备面板样式（例如 `.instance-row`、`.instance-actions`、`.instance-panel`、`.instance-host-system`）和旧设备项样式（例如 `.agent-item`、`.agent-code`）。
- 另外有 `.is-focus`、`.is-focused` 等 Element Plus 运行时状态类，不能因为源码没有字面引用就判断无效；Element Plus 生成类、动态 class、第三方组件 DOM 也不适用简单字符串判死。
- 这 15 个仅列为**疑似未引用/遗留 CSS 清理候选**，不是已确认死 CSS。删除前仍需浏览器实际 DOM 覆盖、运行时 class 和页面交互验证；当前不删除任何规则。

### 本轮结论与后续批次

- [x] 确认 87 个差异 selector 的同名 selector specificity 相同；同一条件下 admin-theme.css 后加载。
- [x] 将 414 组配对按重要性分成 21 双 important、9 主题侧 important、384 普通配对。
- [x] 将 15 个自定义类名未在当前 HTML/JS 找到字面引用的项目列为疑似遗留清理候选。
- [ ] 浏览器 CSSOM/computed style 验证主题覆盖、移动断点和滚动容器。
- [ ] 确认 15 个疑似遗留候选的运行时 DOM/组件引用，决定保留或清理。
- [ ] 完成 30/100/500/1000 设备规模性能基线和网络/CPU trace。
- [ ] 用户明确授权后才进行产品代码批量整理及回归验证。

**状态：静态级联胜出条件已进一步收敛；真实 DOM、浏览器性能和产品实现仍未完成。**


## 第十二轮集中批次：遗留 CSS 候选引用核验与数量口径纠正（2026-12-27）

### 本轮核验范围

再次读取以下当前 `dev` 文件，并核对 Blob SHA：

- `server/web/index.html`：`0be1dda7437bf796c15633b0a669f5cf614f28b2`
- `server/web/app.js`：`9e24cc1eba224a2b06b546bffff0e24b239a42aa`
- `server/web/app.css`：`6bd71576c40ff657e427b19b464921a11a21c8df`
- `server/web/admin-theme.css`：`1c01a07d8ad0a90e205d4002de80ff093d751606`
- `scripts/tests/admin-ui-style-contract.test.py`：`8f1ce956f4396e6ee9e855e7c743aae876951a11`
- `scripts/tests/admin-page-response-contracts.test.js`：`55ef13ae248d512cb7949cc93a95dfff69e1c3ec`

### 数量口径纠正

第十一轮中的“15 个项目自定义类名”表述不够准确。本轮按**唯一自定义类名**重新核对后，当前确认是：

- **10 个唯一项目自定义类名**：`agent-code`、`agent-item`、`instance-row`、`instance-actions`、`instance-panel`、`instance-summary-secondary`、`instance-identity-top`、`instance-statuses`、`instance-host-label`、`instance-host-system`。
- 这些类名共出现在 **17 种差异 selector 形式**中（例如 hover、后代选择器是不同 selector 形式，但不增加唯一类名数量）。
- 在当前 `index.html`、`app.js`、两份现有管理后台静态测试文件中，均未找到以上 10 个类名的字面引用。
- 两份 CSS 文件仍存在这些选择器及对应声明。

### 结论边界

这组证据比单纯只检查 HTML/JS 更强，说明它们是**高优先级疑似遗留 CSS 候选**；但仍不能宣称已确认死 CSS：仓库其他脚本/模板、运行时动态 HTML、组件输出和浏览器运行时 class 仍可能引用它们。当前没有执行 CSS 删除，也没有修改产品代码。

下一步若要正式清理，需先全仓源码引用检索和浏览器运行时 DOM 覆盖验证；通过后再按一批删除，并跑样式契约、页面响应契约及完整 CI。

### 最新 CI 与分支状态

- 本轮台帐提交前的最新 HEAD 为 `9a1214aa7f28a7645c4039d5f5f4225efde2bd0d`。
- 对应 Installer Validation run：`52115073547`，head SHA 精确匹配该提交。
- 本次复核时 run 状态为 `pending`，尚无 jobs 返回；不能判定通过或失败。
- `dev` 相对 `main`：ahead 21、behind 1；差异仍仅为两份台帐文档。
- 当前仍未修改产品代码、未合并 main、未发布或部署。

### 本轮完成项

- [x] 重新核对 10 个自定义类名在 HTML、JS 和现有两份管理后台测试中的字面引用。
- [x] 将唯一类名数与 selector 形式数分开记录，纠正上一轮数量口径。
- [x] 明确标记为高优先级疑似遗留候选，不误判为已确认死 CSS。
- [ ] 全仓动态/静态引用检索。
- [ ] 浏览器运行时 DOM 覆盖验证。
- [ ] 获得授权后批量清理及测试。
- [ ] 最新 SHA 对应 CI 完成并核验所有 job。

**状态：遗留 CSS 候选已从 15 个模糊计数收敛为 10 个唯一自定义类名、17 种 selector 形式；清理决定仍等待全仓与浏览器证据。**


## 第十三轮集中批次：CI 运行归属核验与台帐状态纠偏（2026-12-27）

### 本轮核验依据

- 当前读取分支：`dev`。
- `docs/ADMIN_UI_REFACTOR_CN.md` 当前 Blob SHA：`49094a7a9fb0a9c2d7c9c253c0865c26e89b6642`。
- `dev` 与 `main` 比较结果：`diverged`，ahead 22、behind 1；文件差异仅为：
  - `docs/ADMIN_UI_REFACTOR_CN.md`
  - `docs/agent-control-plane-dns-resolution-and-egress-plan.md`
- `main` 基线仍为 `798c3b169d0bbc998e13256cf2abef7283b4cb1f`。

### CI 状态纠正

- 对提交 `7810542de14fd02c834a38482b8294a9c3f84fb0` 查询到 Installer Validation run `52114337881`，结果为 `completed / cancelled`，不能视为通过。
- 对提交 `86ed4a275eeef9bee5aeb99eef12861258407650` 查询到 Installer Validation run `52115331791`，状态为 `pending`；本轮查询 Jobs 返回空数组，当前没有可核验的 Job 结果。
- 因此当前证据只能表述为：旧 SHA 的一次运行已取消；较新的 `86ed4a2` 对应运行处于 pending 且尚无 Job 明细。**没有证据证明当前 dev 最新提交的 CI 已通过。**
- 不将其他 SHA 的历史成功结果转移到当前提交。

### 本轮工作边界

- 本轮只读取仓库状态、CI 元数据和台帐；未修改产品 HTML/CSS/JS、后端业务代码或测试代码。
- 未合并 `main`，未创建产品代码 PR，未发布、部署或重启服务。
- 不重复执行已完成的 236 项重复 selector 索引、110 项跨文件交集、87 项属性差异候选统计。

### 剩余工作统一收敛

1. **CI 验证**：继续跟踪 run `52115331791`；待其有 Jobs 后逐项检查结论，并确认 head SHA 与最新 dev HEAD 完全一致。
2. **全仓 CSS 引用审计**：针对 10 个唯一疑似遗留自定义类名，检索全部模板、脚本、组件和测试；静态无引用仍不能单独作为删除依据。
3. **浏览器验证**：需要有效的连接浏览器上下文和管理后台测试登录态，才能验证四主题、桌面/移动断点、DOM 命中、computed style、滚动容器及网络/Performance trace。
4. **性能基线**：仍需对 30/100/500/1000 台设备规模测量列表更新、事件分发、CPU/内存和 WebSocket 稳定性；目前没有真实压测结果。
5. **产品实施**：继续遵守用户此前的边界——预览确认不代表产品代码修改授权。未获得明确授权前不修改产品代码。授权后再按 P0/P1 统一批量实施并执行同 SHA 回归。

### 当前总进度判定

- [x] 设计方向、页面范围和主题方案已确认。
- [x] 首轮页面加载与 WebSocket 静态架构审计已完成。
- [x] CSS 重复 selector、跨文件交集和差异候选静态索引已完成。
- [x] 重要性与媒体宽度条件初筛已完成。
- [x] 10 个疑似遗留类名已在指定文件集合中复核，并纠正为候选而非已确认死 CSS。
- [ ] 10 个候选的全仓引用与运行时 DOM 验证。
- [ ] 87 项差异的完整媒体条件/级联层/跨 selector specificity 裁定。
- [ ] 浏览器四主题、多视口、滚动与性能实测。
- [ ] 30/100/500/1000 台设备规模压测。
- [ ] 明确授权后的产品代码统一重构。
- [ ] 最新 dev HEAD 的完整 CI 与实施后回归验收。

**本轮结论：分支差异和 CI 归属已重新核对；run 52115331791 尚无 Job 明细，不能报通过。静态索引已完成，但全仓/浏览器证据、性能基线、产品实施与最终验收仍未完成。当前不提供无证据支持的整体百分比。**


## 第十四轮集中批次：三 Job CI 结果确认与疑似遗留类名复核（2026-12-27）

### CI 结果

- Installer Validation run `52115331791` 对应提交 `86ed4a275eeef9bee5aeb99eef12861258407650`，三个 Job 均已完成且成功：
  - `Validate native S5M-Server installer`：success。
  - `Validate local PostgreSQL 17 test runner`：success。
  - `Validate S5M-Agent runtime`：success。
- 该成功结果只适用于 `86ed4a2`，不能代替最新台帐提交的 CI。
- 最新台帐提交前的 HEAD `d1ce6d06031cd2a2f538a056f3ce209fc9e2ca1b` 已关联到 Installer Validation run `52115486853`。本轮查询时 Agent runtime Job 已 success，Native Server installer 与 PostgreSQL 17 runner 仍为 in_progress；尚不能判定该 run 整体通过。

### 10 个疑似遗留类名再次核验

本轮从 `dev` 重新读取 `app.css`、`admin-theme.css`、`index.html` 和 `app.js`，并核对两份管理后台静态测试文件：

- 10 个类名均存在于 CSS 样式定义中。
- 本轮这六份文件中，除两份 CSS 定义外，没有在 HTML、JS 和两份测试文件发现这些候选类名的直接字面引用。
- 因此候选仍属于“CSS 中存在、当前指定模板/脚本/测试未见直接引用”；不是已确认死 CSS。
- GitHub 代码搜索工具当前覆盖默认分支，不能把默认分支搜索结果冒充 `dev` 全仓结果。本轮不宣称已完成完整仓库范围检索。
- 未删除任何规则，未修改 CSS/HTML/JS 或测试。

### 本轮工作边界

- 只读取 CI、源码与台帐并更新本台帐。
- 未修改产品代码；未合并 main；未发布、部署或重启。
- 不重复执行已经完成的 236 项 selector 索引、110 项跨文件交集和 87 项属性差异初筛。

### 剩余工作与优先级

1. **P0 CI**：完成并核验 run `52115486853` 的剩余两个 Job；随后对本轮最新提交确认是否有精确匹配的 CI run。
2. **P1 CSS 引用**：在可读取 dev 完整 Git tree/源码的环境中完成全仓静态引用检索；再结合浏览器运行时 DOM 覆盖决定 10 个候选保留或清理。
3. **P1 浏览器验证**：需恢复有效的连接浏览器上下文和测试登录态，完成四主题、桌面/移动视口、DOM/computed style、滚动容器、网络瀑布图与 Performance trace。
4. **P1 性能基线**：完成 30/100/500/1000 台设备规模下列表更新、事件分发、CPU/内存及 WebSocket 指标测量。
5. **P2 产品实施**：仍需用户明确授权后才可统一批量修改产品代码；随后执行样式契约、页面响应契约、完整 CI 与浏览器回归。

### 当前进度判定

- [x] 设计方向和六页面/四主题范围确认。
- [x] 首轮页面加载与 WebSocket 静态架构审计。
- [x] 236 项重复 selector 索引、110 项跨文件交集、87 项属性差异候选。
- [x] 媒体宽度与 `!important` 初筛。
- [x] 10 个疑似遗留类名在指定六文件中的引用核对。
- [x] run `52115331791` 三个 Job 全部成功（仅对应 SHA `86ed4a2`）。
- [ ] run `52115486853` 两个剩余 Job 完成并核验。
- [ ] 最新台帐 SHA 的 CI 精确匹配与通过。
- [ ] 10 个候选全仓引用与运行时 DOM 验证。
- [ ] 87 项完整级联裁定及浏览器实测。
- [ ] 30/100/500/1000 台性能基线。
- [ ] 明确授权后的产品代码统一重构及最终回归。

**本轮结论：旧 SHA `86ed4a2` 的 Installer Validation 三个 Job 已全部成功；较新 SHA `d1ce6d0` 的 run 仍有两个 Job 执行中。10 个候选类名在指定源码文件中未发现直接模板/脚本引用，但尚未完成 dev 全仓及浏览器运行时验证。产品代码仍未修改。**


## 第十五轮集中批次：CI 收敛状态与 dev 源码树核验（2026-12-27）

### 当前分支与源码树

- 本轮读取 `dev` 分支 HEAD：`8906b41bc7c42fcb4f8ac368a03731577ce3732d`。
- 递归 Git tree 返回 372 个文件，`truncated=false`；其中 web 相关文件包含 `server/web/app.css`、`admin-theme.css`、`app.js`、`index.html` 及 vendor 文件。
- 该结果确认可枚举完整 Git tree，但本轮尚未逐个读取 372 个 blob 并全文检索，因此不能将 10 个类名标记为“全仓无引用”。全仓引用审计仍未完成。
- 本轮没有修改产品代码。

### CI 最新状态

- run `52115331791`（SHA `86ed4a2`）：三个 Job 全部 success。
- run `52115486853`（SHA `d1ce6d0`）：Agent runtime 与 PostgreSQL 17 runner success；Native S5M-Server installer 仍为 in_progress。整体仍为 in_progress，不能报全绿。
- 当前 HEAD `8906b41bc7c42fcb4f8ac368a03731577ce3732d` 已查到精确匹配的 Installer Validation run `52116159595`，状态为 pending，尚无可核验 Job 结果。
- 不把其他 SHA 的成功结果挪用为当前 HEAD 的 CI 结果。

### 本轮剩余任务重新排序

1. **P0 CI**：跟踪 `52116159595`，并继续收敛旧 run `52115486853` 的 Native installer Job；最终只以当前目标 SHA 的完整成功作为该提交验证通过。
2. **P1 全仓 CSS 引用**：基于本轮已确认的完整 dev tree，批量读取适用的源文件 blob，检索 10 个候选类名；排除 vendor/minified 误命中并保留文件路径、行号。尚未执行完毕。
3. **P1 浏览器验证**：连接浏览器和有效测试登录态后，批量完成六页面、四主题、桌面/移动视口、DOM/computed style、滚动和 Performance trace。
4. **P1 性能测试**：完成 30/100/500/1000 台设备规模下列表刷新、事件分发、CPU/内存与 WebSocket 指标采样。
5. **P2 产品实施**：遵守此前明确边界，未取得明确授权前不修改产品代码；授权后按风险分组集中实施并完整回归。

### 状态清单

- [x] 六页面、四主题设计方向确认。
- [x] 页面加载和 WebSocket 首轮静态架构审计。
- [x] 236 项重复 selector 索引、110 项跨文件交集、87 项属性差异初筛。
- [x] CSS 媒体宽度与 `!important` 初筛。
- [x] 10 个候选在指定六文件中的直接字面引用复核。
- [x] Git tree 完整性核验（372 blobs，未截断）。
- [x] run `52115331791` 三 Job 全部成功（仅 SHA `86ed4a2`）。
- [ ] run `52115486853` Native installer Job 完成。
- [ ] 当前 HEAD `8906b41` 的 run `52116159595` 全部 Job 成功。
- [ ] 10 个候选全仓逐文件引用检索与浏览器 DOM 裁定。
- [ ] 87 项差异完整级联裁定及浏览器实测。
- [ ] 30/100/500/1000 台设备性能基线。
- [ ] 明确授权后的产品代码统一重构和最终回归。

**本轮结论：已确认 dev tree 完整可枚举，CI 最新 HEAD 已有精确匹配运行但仍 pending；旧 run 仍有一个 Job 进行中。全仓 CSS 引用、浏览器实测、性能测试和产品实施均未完成。不得给出未经实测的整体百分比。**


## 第十六轮集中批次：候选类名仓库代码搜索与 CI 状态收敛（2026-12-27）

### 10 个疑似遗留 CSS 类名检索结果

本轮针对以下 10 个类名逐项执行 GitHub 仓库代码搜索：

- `agent-code`
- `agent-item`
- `instance-row`
- `instance-actions`
- `instance-panel`
- `instance-summary-secondary`
- `instance-identity-top`
- `instance-statuses`
- `instance-host-label`
- `instance-host-system`

每个类名的代码搜索均返回 2 个匹配文件，且匹配文件只有：

- `server/web/app.css`
- `server/web/admin-theme.css`

结合本轮 Git compare：`dev` 相对 `main` 的产品文件没有差异，差异仅为两份台帐文档。因此默认分支代码搜索结果可用于当前 dev 产品代码的交叉核对。

**结论边界：**当前代码搜索证据表明这 10 个类名只在两份 CSS 样式文件中出现，未检索到模板、JS、测试或其他产品代码引用。该结果足以将其列为“静态代码引用缺失候选”，但不能直接删除：Vue 运行时动态 class、服务端生成 DOM、外部集成或浏览器状态仍需运行时核验。未删除 CSS。

### CI 状态更新

- run `52115486853`，SHA `d1ce6d06031cd2a2f538a056f3ce209fc9e2ca1b`：三个 Job 现已全部 success。
- run `52116159595`，SHA `8906b41bc7c42fcb4f8ac368a03731577ce3732d`：三个 Job 全部 success。
- 当前 dev HEAD `9f773daab1bd88dcfb9fadabe2cb3c067d7dfd28`：精确匹配 run `52116304353`，Agent runtime success；Native Server installer 与 PostgreSQL 17 runner 仍 in_progress，整体尚未通过。
- 上述成功只适用于各自对应 SHA，不转移为当前 HEAD 的验证结论。

### 本轮工作边界

- 只读仓库代码搜索、分支比较、CI 状态；更新本台帐。
- 未修改产品代码、测试代码或 CSS；未删除任何候选规则。
- 未合并 main、未发布、未部署、未重启服务。

### 剩余任务与集中执行顺序

1. **P0 当前 SHA CI**：收敛 run `52116304353` 的两个剩余 Job；当前台帐提交产生新 SHA 后，再核验新 SHA 是否触发 CI。
2. **P1 运行时 CSS 裁定**：10 个候选已完成静态代码搜索，下一步不再重复搜索；只做浏览器 DOM/class/computed-style 核验，确认是否动态生成及是否实际命中。
3. **P1 级联裁定**：对 87 项差异候选按 P0/P1 风险批量检查完整 media 条件、specificity、origin/layer/importance 与加载顺序；浏览器 computed style 为最终依据。
4. **P1 浏览器与性能**：六页面、四主题、桌面/移动视口；30/100/500/1000 设备规模性能采样。当前尚无有效浏览器 Performance trace 或真实设备规模压测数据。
5. **P2 产品重构**：继续遵守用户此前的明确边界，尚未获得明确产品代码修改授权，不修改 HTML/CSS/JS/后端业务代码或测试代码。

### 状态清单

- [x] 六页面、四主题设计方向确认。
- [x] 页面加载与 WebSocket 首轮静态架构审计。
- [x] 236 项重复 selector 索引、110 项跨文件交集、87 项属性差异初筛。
- [x] 媒体宽度与 `!important` 初筛。
- [x] 10 个候选类名仓库代码搜索：每项只命中两份 CSS 文件。
- [x] run `52115486853` 三 Job 全部成功（SHA `d1ce6d0`）。
- [x] run `52116159595` 三 Job 全部成功（SHA `8906b41`）。
- [ ] 当前 HEAD `9f773da` 的 run `52116304353` 全部 Job 成功。
- [ ] 10 个候选运行时 DOM/class/computed-style 裁定。
- [ ] 87 项差异完整级联裁定。
- [ ] 六页面、四主题、桌面/移动浏览器实测。
- [ ] 30/100/500/1000 设备性能基线。
- [ ] 明确授权后的产品代码统一重构与最终回归。

**本轮结论：10 个候选类名已完成静态仓库代码搜索，当前证据均只在两份 CSS 文件中出现；两条历史 SHA 的 Installer Validation 已全绿。当前 dev HEAD 对应 CI 仍有两个 Job 执行中。静态审计的候选清单已收敛，下一步应转向浏览器运行时验证和性能实测，不再反复做相同代码搜索。**


## 第十七轮集中批次：最新 SHA CI 排队与浏览器验证环境阻塞（2026-12-27）

### 最新分支与 CI 核验

- 当前 `dev` HEAD：`75452ef418895e082678dbaeb287fe7518468bd1`。
- 当前 HEAD 精确匹配 Installer Validation run：`52116877895`。
- 截至本轮核验，该 run 状态为 `pending`，Jobs 列表尚未产生可读取结果；不能认定通过或失败。
- 上一轮 run `52116304353` 对应 SHA `9f773daab1bd88dcfb9fadabe2cb3c067d7dfd28`，Agent runtime 成功；Native Server installer 与 PostgreSQL 17 runner 仍为 `in_progress`。本轮再次读取时整体仍未完成。
- 历史 run `52115486853`（SHA `d1ce6d0`）与 `52116159595`（SHA `8906b41`）均为三 Job 全部 success；仅对各自 SHA 有效。
- 当前 SHA 的 pending CI 不得由历史 SHA 的成功替代。

### 浏览器实测环境检查

- 尝试读取已连接浏览器标签页时，浏览器连接返回：需要 originating browser context，要求在带有已连接扩展的浏览器中打开 ChatGPT 后重试。
- 因此本轮无法取得管理后台实际页面 DOM、登录态、computed style、移动视口或 Performance trace。
- 这是当前执行环境的访问阻塞，不代表 S5M 管理后台本身故障。
- 浏览器实测任务保持未完成；不得用静态代码检查替代运行时结论。

### 本轮执行边界

- 只核验 GitHub 分支、CI、台帐及浏览器连接状态。
- 未修改产品代码、CSS、JS、后端或测试。
- 未删除 10 个候选 CSS 规则。
- 未合并 main、未发布、未部署、未重启服务。

### 剩余工作重排

1. **P0 CI 收敛**：跟踪 run `52116877895`，待其产生 Job 后核对三项结果；同时跟踪旧 run `52116304353`，避免遗留运行状态不明。
2. **P1 浏览器连接恢复后批量实测**：一次性检查六页面、四主题、桌面/移动视口；核对 10 个候选类名的 DOM 命中、动态 class 和 computed style。
3. **P1 CSS 级联**：对 87 项候选完成完整媒体条件、specificity、层级、重要性和最终 computed style 裁定；不按静态计数直接删规则。
4. **P1 性能**：采集 30/100/500/1000 设备负载下 CPU、内存、列表渲染、事件更新和 WebSocket 指标。
5. **P2 产品实施**：继续遵守此前明确边界；未获明确授权前不修改产品代码和测试代码。

### 状态清单更新

- [x] 10 个候选 CSS 类名静态仓库搜索完成。
- [x] 两条历史 SHA 的 Installer Validation 三 Job 全部成功。
- [ ] run `52116304353`（SHA `9f773da`）三 Job 全部成功；当前仍有两个 Job 未结束。
- [ ] run `52116877895`（当前 SHA `75452ef`）三 Job 全部成功；当前 pending、尚无 Job 结果。
- [ ] 浏览器连接恢复并完成六页面、四主题、桌面/移动实测。
- [ ] 10 个候选 CSS 类名运行时裁定。
- [ ] 87 项 CSS 差异级联裁定。
- [ ] 30/100/500/1000 设备性能基线。
- [ ] 明确授权后的产品代码统一重构与最终回归。

**本轮结论：最新 dev SHA 已有精确匹配 CI，但仍处 pending；旧 SHA 的 CI 仍有两个 Job 未结束。浏览器验证因当前浏览器上下文不可用而无法执行。本轮只更新台帐，没有修改产品代码。整体完成百分比继续不作虚报。**


## 第十八轮集中批次：历史 CI 收敛与最新 HEAD 验证启动（2026-12-27）

### 本轮核验结果

- 当前 `dev` HEAD：`68fd04302cb0b06f58a0e2d494237e0098258f83`，与本轮核验的分支头一致。
- 上轮 run `52116304353`（SHA `9f773daab1bd88dcfb9fadabe2cb3c067d7dfd28`）三个 Job 已全部完成并成功：
  - Native S5M-Server installer：success。
  - S5M-Agent runtime：success。
  - PostgreSQL 17 test runner：success。
- 当前 HEAD `68fd043` 已触发精确匹配的 Installer Validation run `52117072410`。本轮检查时三个 Job 均已启动，尚未整体完成：
  - PostgreSQL 17 test runner：生产默认本地 PostgreSQL 17 测试步骤仍在执行。
  - Native S5M-Server installer：容器初始化、ShellCheck、安装器契约及前置检查已通过；数据库测试角色创建步骤仍在执行，Go tests 和后续步骤尚未开始。
  - S5M-Agent runtime：入口、Mihomo 初始化、RouterOS 卷初始化、无 SmartDNS 入口检查、s6 生命周期检查已通过；Agent unit tests 正在执行。
- run `52116877895` 对应上一 SHA `75452ef`，本轮 Jobs 查询仍为空；不把该运行算作通过，也不将其结果转移到当前 SHA。
- 当前 SHA 的最终 CI 结论必须等待 run `52117072410` 三个 Job 全部完成后再判定。

### 分支差异复核

- `main` HEAD：`798c3b169d0bbc998e13256cf2abef7283b4cb1f`。
- `dev` 相对 `main`：ahead 27、behind 1，状态 diverged。
- 当前比较结果中的差异文件仍只有两份跟进文档：
  - `docs/ADMIN_UI_REFACTOR_CN.md`
  - `docs/agent-control-plane-dns-resolution-and-egress-plan.md`
- 本轮未合并 main；没有产品代码差异被提交。

### 剩余工作与批量执行顺序

1. **P0 当前 SHA CI**：跟踪 `52117072410`，三个 Job 全部结束后逐项核对结果；若失败，按失败日志归因，不以历史 SHA 结果替代。
2. **P1 浏览器运行时验收**：当前仍缺有效的连接浏览器上下文与后台测试登录态；恢复后集中完成六页面、四主题、桌面/平板/手机视口、DOM/computed style、滚动与 Performance trace。未取得浏览器证据前不宣称视觉或性能验收通过。
3. **P1 CSS 级联裁定**：已有 236 项重复 selector 索引、110 项跨文件交集、87 项属性差异候选及媒体/重要性初筛；不重复统计，待浏览器证据可用后按风险批量裁定。
4. **P1 设备规模性能基线**：30/100/500/1000 台设备的事件更新、列表渲染、CPU/内存和 WebSocket 稳定性仍无实测数据。
5. **P2 产品代码实施**：继续遵守用户此前明确的授权边界。当前仅获准预览与审计，尚未获准修改仓库产品代码；因此 HTML/CSS/JS、后端业务代码和测试代码均未改动。

### 当前状态清单

- [x] 六页面、四主题设计方向及预览方案确认。
- [x] 首轮页面初始化、按需数据加载、请求合并和 WebSocket 生命周期静态审计。
- [x] CSS 重复 selector、跨文件交集、属性差异及初步媒体/重要性筛查。
- [x] 10 个疑似遗留类名静态仓库搜索；未据此擅自删除 CSS。
- [x] run `52116304353`（SHA `9f773da`）三个 Job 全部 success。
- [x] 当前 HEAD `68fd043` 的精确匹配 CI run `52117072410` 已启动。
- [ ] run `52117072410` 三个 Job 全部完成并通过。
- [ ] 六页面、四主题、桌面/平板/手机真实浏览器验收。
- [ ] 10 个候选类名运行时 DOM/class/computed-style 裁定。
- [ ] 87 项差异候选完整级联裁定。
- [ ] 30/100/500/1000 台设备性能实测。
- [ ] 获得明确授权后的产品代码集中实施及同 SHA 完整回归。

**本轮结论：上一轮遗留的 `9f773da` CI 已收敛为 3/3 全绿；当前最新 `68fd043` 的 CI 已实际启动且三项均在执行，不能提前报绿。分支比较确认差异仍仅为两份台帐文档。产品代码未修改、未合并 main、未发布或部署。整体完成率仍不以静态审计或文档轮次虚报。**


## 第十九轮集中批次：最新 CI 持续跟踪与剩余任务收敛（2026-12-27）

### 本轮核验结果

- 当前 `dev` HEAD：`4c26f80f2dc64ec5d4d80d0a429ee9b035240ea4`。
- 对当前 HEAD 查询到精确匹配 Installer Validation run：`52117259539`，状态仍为 `pending`；Jobs API 尚未返回 Job 明细。不能认定通过或失败。
- 前一轮 run `52117072410` 对应 SHA `68fd04302cb0b06f58a0e2d494237e0098258f83`。本轮再次核验：
  - `Validate S5M-Agent runtime`：success。
  - `Validate native S5M-Server installer`：in_progress，当前停留在 Go tests 步骤。
  - `Validate local PostgreSQL 17 test runner`：in_progress，当前停留在 production-default local PostgreSQL 17 test path。
  - 无失败 Job 或失败步骤；两个 Job 仍未结束，整体不能报通过。
- run `52116304353`（SHA `9f773da`）上一轮已确认 3/3 success；该结果只适用于该 SHA。

### 分支与变更范围

- 当前 `dev` HEAD 仍为 `4c26f80f2dc64ec5d4d80d0a429ee9b035240ea4`。
- 当前 `main` HEAD 仍为 `798c3b169d0bbc998e13256cf2abef7283b4cb1f`；此前 compare 显示 dev ahead 28、behind 1，差异仅为两份台帐文档。
- 本轮未修改产品代码或测试代码，未合并 main、未发布、未部署、未重启服务。

### 剩余工作按依赖集中排序

1. **P0 CI 收敛**：继续跟踪 `52117072410` 的 Server/ PostgreSQL 两个 Job；同时等待当前 HEAD 的 `52117259539` 从 pending 进入可读取 Job 状态。只有当前目标 SHA 的三个 Job 全部 success 才能关闭该项。
2. **P1 浏览器验收**：六页面、四主题、桌面/平板/手机视口、DOM/computed style、滚动容器和网络/Performance trace 仍未实测。先恢复带连接扩展的浏览器上下文及有效后台测试登录态，再集中一次完成；此前连接失败，不代表产品本身故障。
3. **P1 CSS 级联裁定**：保留既有 236 项重复 selector、110 项跨文件交集、87 项属性差异候选统计，不再重复盘点；待浏览器 DOM 和 computed style 可用后，按 P0/P1 风险批量裁定，禁止静态重复计数直接删规则。
4. **P1 规模性能测试**：30/100/500/1000 台设备规模下的列表更新、事件分发、CPU/内存和 WebSocket 稳定性尚无实测数据；需测试环境与可复现数据集。
5. **P2 产品实施**：用户此前明确要求未经明确同意不得修改仓库代码。当前没有新的修改授权，故继续只读审计和台帐跟踪；HTML/CSS/JS、后端业务及测试代码均不得改动。获得明确授权后再将可实施项按依赖合并为少量大批次，完成同 SHA 测试与浏览器回归。

### 状态清单

- [x] 六页面、四主题预览设计确认。
- [x] 页面加载、数据请求、WebSocket 生命周期静态架构审计。
- [x] CSS selector 重复、跨文件交集、属性差异及初步媒体/重要性筛查。
- [x] 10 个疑似遗留类名静态搜索；未误判为可直接删除。
- [x] run `52116304353`（SHA `9f773da`）三个 Job 全部成功。
- [x] run `52117072410` 的 Agent Runtime Job 成功。
- [ ] run `52117072410` 的 Native Server installer 与 PostgreSQL 17 两个 Job 完成。
- [ ] 当前 HEAD `4c26f80` 的 run `52117259539` 产生 Job 并完成 3/3 成功。
- [ ] 浏览器六页面/四主题/多视口验收及 10 个候选类名运行时裁定。
- [ ] 87 项 CSS 差异候选完整级联裁定。
- [ ] 30/100/500/1000 台设备性能基线。
- [ ] 明确授权后的产品代码集中实施及同 SHA 完整回归。

**本轮结论：当前 HEAD 的 CI 仍在 pending，上一 SHA 的两个测试 Job 仍在执行；已有 Agent Runtime 成功但不能代表整轮通过。当前可独立完成的静态审计已基本收敛，剩余关键路径是 CI、浏览器实测、规模性能基线和等待明确授权的产品实施。没有新的产品代码变更。**


## 第二十轮集中批次：CI 完整收敛与当前 HEAD 三 Job 验证（2026-12-27）

### 本轮 CI 状态

- 当前 `dev` HEAD：`85f66588aadf2b18e95a19bade61bb9956a74a25`。
- 前一轮 run `52117072410`（SHA `68fd04302cb0b06f58a0e2d494237e0098258f83`）本轮复查已全部完成：
  - `Validate native S5M-Server installer`：success。
  - `Validate S5M-Agent runtime`：success。
  - `Validate local PostgreSQL 17 test runner`：success。
  - 该 SHA 的 Installer Validation 为 3/3 success。
- run `52117259539`（SHA `4c26f80`）Jobs 查询仍为空；不计为成功，也不将其作为当前 HEAD 的验证。
- 当前 HEAD `85f66588` 精确匹配 run `52117427152`。本轮检查时三个 Job 均已启动，全部仍为 in_progress，未发现失败步骤：
  - Agent Runtime：正在执行 s6/Mihomo 服务生命周期验证。
  - Native Server installer：容器初始化阶段。
  - PostgreSQL 17 runner：Checkout 阶段。
- 当前 HEAD 的 CI 尚未完成；只有三个 Job 全部 success 才能关闭。

### 分支状态

- `main` HEAD：`798c3b169d0bbc998e13256cf2abef7283b4cb1f`。
- `dev` 相对 `main`：ahead 29、behind 1，状态 diverged。
- compare 结果的差异文件仍只有两份台帐文档：`docs/ADMIN_UI_REFACTOR_CN.md` 与 `docs/agent-control-plane-dns-resolution-and-egress-plan.md`。
- 本轮未合并 main，未修改产品代码或测试代码，未发布、部署或重启服务。

### 剩余任务合并与执行顺序

1. **P0 当前 HEAD CI**：跟踪 `52117427152` 三个 Job；完成后检查所有步骤结论。若成功，记录该精确 SHA 全绿；若失败，按具体步骤定位，不扩大无关范围。
2. **P1 浏览器运行时验收**：六页面、四主题、桌面/平板/手机视口、DOM/computed style、横向溢出、网络瀑布和 Performance trace 尚未完成。当前仍缺有效的连接浏览器上下文与测试登录态；环境恢复后集中一次执行。
3. **P1 CSS 级联裁定**：不重复已完成的 236 项 selector 索引、110 项跨文件交集、87 项属性差异初筛。剩余是结合真实 DOM/computed style 和完整媒体条件作最终裁定，不凭静态计数删除。
4. **P1 规模性能基线**：30/100/500/1000 台设备的事件处理、列表更新、CPU/内存及 WebSocket 稳定性仍无实测证据。
5. **P2 产品实施**：仍受用户此前“未经明确同意不要修改仓库代码”的要求约束。本轮没有新的产品代码修改授权，故不改 HTML/CSS/JS、后端业务或测试代码；授权后再按依赖分组集中批量实施和同 SHA 回归。

### 状态清单

- [x] 六页面、四主题预览方案确认。
- [x] 页面初始化、按需加载、请求合并和 WebSocket 生命周期静态架构审计。
- [x] CSS 重复 selector、跨文件交集、属性差异及媒体/重要性初筛。
- [x] 10 个疑似遗留类名静态仓库检索；未擅自删除。
- [x] run `52116304353`（SHA `9f773da`）3/3 success。
- [x] run `52117072410`（SHA `68fd043`）3/3 success。
- [ ] run `52117427152`（当前 HEAD `85f66588`）3/3 success。
- [ ] 浏览器六页面、四主题、多视口及 WebSocket 实际运行验收。
- [ ] 10 个候选类名运行时 DOM/computed-style 裁定。
- [ ] 87 项 CSS 属性差异候选完整级联裁定。
- [ ] 30/100/500/1000 台设备性能基线。
- [ ] 明确授权后的产品代码批量实施和最终回归。

**本轮结论：上一 SHA `68fd043` 的三 Job CI 已全部成功，当前 HEAD `85f66588` 的精确匹配 CI 已启动且三个 Job 均在执行。静态审计阶段已收敛；项目剩余关键路径是当前 CI、浏览器实测、规模性能基线，以及等待明确授权的产品代码实施。未虚报整体完成率，未修改产品代码。**


## 第二十一轮集中批次：Agent Runtime 收敛与最新 HEAD CI 排队跟踪（2026-12-27）

### 本轮 CI 复核

- 当前 `dev` HEAD：`161c2e6757dc33ee80a39768968c456cdfd26840`；其父提交为 `85f66588aadf2b18e95a19bade61bb9956a74a25`，本轮 HEAD 仍是台帐文档提交。
- 基线 run `52117427152`（SHA `85f66588`）复核结果：
  - `Validate S5M-Agent runtime`：success。
  - `Validate native S5M-Server installer`：in_progress，当前步骤仍为 Go tests；未见失败步骤。
  - `Validate local PostgreSQL 17 test runner`：in_progress，当前步骤为 production-default local PostgreSQL 17 test path；未见失败步骤。
  - 因两个 Job 尚未结束，该 run 整体不能标记成功。
- 当前 HEAD `161c2e6` 的精确匹配 push run 为 `52117558872`，workflow `Installer Validation`，状态 `pending`；Jobs API 当前返回空列表。不能据此推断任务成功或失败。
- 之前 SHA `68fd043` 的三 Job 全部成功结论仍只适用于该 SHA，不转移到后续提交。

### 本轮分支与变更范围

- `main` HEAD：`798c3b169d0bbc998e13256cf2abef7283b4cb1f`。
- `dev` 相对 `main`：ahead 30、behind 1，状态 diverged。
- compare 结果仍只有两份文档有差异：本台帐 `docs/ADMIN_UI_REFACTOR_CN.md` 与 `docs/agent-control-plane-dns-resolution-and-egress-plan.md`。
- 本轮仅更新本台帐；未修改产品代码、测试代码或 CSS，未合并 main、未发布、未部署、未重启服务。

### 剩余工作合并清单

1. **P0 CI 收敛**：先等 `52117427152` 的 Server installer 与 PostgreSQL 17 Job 完成，再等 `52117558872` 产生 Jobs 并核对三项结论。以精确 SHA 为单位记录，不跨提交借用成功状态。
2. **P1 浏览器运行时验收**：恢复已连接的浏览器上下文和后台测试登录态后，集中完成六页面、四主题、桌面/平板/手机视口、DOM/class/computed-style、横向溢出、网络瀑布与 Performance trace。当前没有真实浏览器验收证据。
3. **P1 CSS 最终裁定**：沿用既有 10 个候选类名和 87 项属性差异候选，不重复静态搜索；基于实际 DOM、完整媒体条件和 computed style 批量判断，不按静态重复数量直接删除规则。
4. **P1 规模性能基线**：30/100/500/1000 台设备的列表更新、事件处理、CPU/内存与 WebSocket 指标仍无实测结果；需要可用的测试环境和可复现数据集。
5. **P2 产品代码实施**：继续遵守“未经明确同意不要修改仓库代码”的既有边界。当前没有新的产品代码修改授权，因此不改 HTML/CSS/JS、后端业务代码或测试代码；获得明确授权后再合并为少数大批次实施并同 SHA 回归。

### 状态清单

- [x] 六页面、四主题预览方案确认。
- [x] 页面初始化、按需加载、请求合并和 WebSocket 生命周期静态架构审计。
- [x] CSS 重复 selector、跨文件交集、87 项属性差异及媒体/重要性初筛。
- [x] 10 个候选 CSS 类名静态仓库搜索；未擅自删除。
- [x] run `52117072410`（SHA `68fd043`）三 Job success。
- [x] run `52117427152`（SHA `85f66588`）Agent Runtime Job success。
- [ ] run `52117427152` 的 Native Server installer 与 PostgreSQL 17 两个 Job 完成。
- [ ] 当前 HEAD `161c2e6` 的 run `52117558872` 产生 Jobs 并完成 3/3 success。
- [ ] 六页面、四主题、多视口浏览器验收与 10 个候选类名运行时裁定。
- [ ] 87 项 CSS 差异候选完整级联裁定。
- [ ] 30/100/500/1000 台设备性能基线。
- [ ] 明确授权后的产品代码集中实施及最终回归。

**本轮结论：Agent Runtime 已从上一轮的执行中收敛为成功；Server installer 与 PostgreSQL 17 仍在执行，最新 HEAD 的精确匹配 CI 仍 pending。静态审计已收敛，剩余关键路径是 CI 收敛、浏览器实测、规模性能基线，以及等待明确授权的产品代码实施。不得给出未经实测的整体完成百分比。**



## 第二十二轮集中批次：上一基线 CI 全绿与最新 HEAD 验证重新收敛（2026-12-27）

### 本轮 CI 复核

- 当前 dev HEAD：`45c32bcc929965bdf6b38ce4831a288cce2b859d`，父提交为 `161c2e6757dc33ee80a39768968c456cdfd26840`；本轮提交仍为台帐文档更新。
- 上一产品代码基线 `85f66588aadf2b18e95a19bade61bb9956a74a25` 的 run `52117427152` 已全部收敛为 3/3 success：
  - Validate S5M-Agent runtime：success。
  - Validate native S5M-Server installer：success；Go tests 与 Agent list handler benchmarks 均完成。
  - Validate local PostgreSQL 17 test runner：success；production-default local PostgreSQL 17 test path 完成。
- 上一文档 HEAD `161c2e6757dc33ee80a39768968c456cdfd26840` 的 run `52117558872` 最终结论为 cancelled，不计作成功或失败测试；该 SHA 后续由新提交取代。
- 当前 HEAD `45c32bcc929965bdf6b38ce4831a288cce2b859d` 的精确 push run 为 `52117832691`，Installer Validation。本轮查询时：
  - Validate S5M-Agent runtime：success。
  - Validate native S5M-Server installer：in_progress，Go tests 正在执行。
  - Validate local PostgreSQL 17 test runner：in_progress，production-default local PostgreSQL 17 test path 正在执行。
  - 尚无失败 Job；但两个 Job 未结束，当前 HEAD CI 不能标记通过。

### 分支与变更范围

- main HEAD：`798c3b169d0bbc998e13256cf2abef7283b4cb1f`。
- dev 相对 main：ahead 31、behind 1，状态 diverged。
- compare 仍显示仅两份台帐文档有差异：`docs/ADMIN_UI_REFACTOR_CN.md` 与 `docs/agent-control-plane-dns-resolution-and-egress-plan.md`。
- 本轮只更新本台帐；未修改产品 HTML/CSS/JS、后端业务或测试代码，未合并 main、未发布、未部署、未重启服务。

### 剩余工作与集中批次顺序

1. **P0 当前 HEAD CI**：跟踪 run `52117832691` 的 Server installer 与 PostgreSQL 17 两个 Job，逐项确认结束结论；不把上一 SHA 的成功状态转移到当前 SHA。
2. **P1 浏览器运行时验收**：仍需可用的已连接浏览器上下文和后台测试登录态；条件具备后一次性覆盖六页面、四主题、桌面/平板/手机视口、DOM/class/computed-style、横向溢出、网络瀑布及 Performance trace。
3. **P1 CSS 最终裁定**：沿用已完成的 10 个候选类名静态搜索和 87 项属性差异候选初筛；待真实 DOM 与 computed style 可用后集中裁定，不重复静态盘点、不按候选计数直接删规则。
4. **P1 规模性能基线**：30/100/500/1000 台设备的列表更新、事件处理、CPU/内存与 WebSocket 稳定性仍无实测数据，需要可复现的测试环境和数据集。
5. **P2 产品代码实施**：继续遵守用户此前“未经明确同意不要修改仓库代码”的要求；当前没有新增产品代码修改授权，故不改产品代码。获得明确授权后再将可实施项合并为少数大批次，并以同一 SHA 完成回归。

### 状态清单

- [x] 六页面、四主题预览方案确认。
- [x] 页面初始化、按需加载、请求合并和 WebSocket 生命周期静态架构审计。
- [x] CSS 重复 selector、跨文件交集、87 项属性差异及媒体/重要性初筛。
- [x] 10 个候选 CSS 类名静态仓库搜索；未擅自删除。
- [x] run `52117072410`（SHA `68fd043`）3/3 success。
- [x] run `52117427152`（SHA `85f66588`）3/3 success。
- [x] run `52117558872`（SHA `161c2e6`）已明确结束为 cancelled，未计作通过。
- [ ] 当前 HEAD `45c32bcc` 的 run `52117832691` 三 Job 全部完成并成功。
- [ ] 六页面、四主题、多视口浏览器验收及候选类名运行时裁定。
- [ ] 87 项 CSS 差异候选完整级联裁定。
- [ ] 30/100/500/1000 台设备性能基线。
- [ ] 获得明确授权后的产品代码集中实施及最终回归。

**本轮结论：上一产品代码基线 `85f66588` 的三项 CI 已全部成功，清除了此前长期未完成的两个 Job。最新 HEAD `45c32bcc` 的 CI 已启动，Agent Runtime 成功，Server installer 与 PostgreSQL 17 仍在执行；上一文档 SHA 的 run 被取消，不作为通过证据。静态审计已收敛，剩余关键路径转为当前 CI、浏览器实测、规模性能基线和等待明确授权的产品代码实施。整体完成率不以文档轮次或静态审计数量虚报。**



## 第二十三轮集中批次：CI 长时间未收敛与最新 HEAD 排队核验（2026-12-27）

### 本轮 CI 与分支核验

- 当前 dev HEAD：`e3a402fdb6d15a0317d0174100b131c4774fab4d`，本轮核验未发现后续提交。
- 上一产品代码基线 `85f66588aadf2b18e95a19bade61bb9956a74a25` 的 run `52117427152` 仍为已确认 3/3 success。
- 当前仍在执行的基线 run `52117832691` 精确对应 SHA `45c32bcc929965bdf6b38ce4831a288cce2b859d`。本轮复核状态没有变化：
  - Validate S5M-Agent runtime：success。
  - Validate native S5M-Server installer：in_progress，仍停留在 Go tests。
  - Validate local PostgreSQL 17 test runner：in_progress，仍停留在 production-default local PostgreSQL 17 test path。
  - 未见失败 Job，但两个 Job 长时间未收敛，不能标记整轮成功。
- 当前 HEAD `e3a402fdb6d15a0317d0174100b131c4774fab4d` 的精确 push run 为 `52118082005`，状态 pending，Jobs API 返回空列表。当前 HEAD 的 CI 尚未实际开始可读的 Job 阶段。
- run `52117558872` 对应 SHA `161c2e6`，最终为 cancelled，不计作通过。

### 分支与变更范围

- main HEAD：`798c3b169d0bbc998e13256cf2abef7283b4cb1f`。
- dev 相对 main：ahead 32、behind 1，状态 diverged。
- compare 仍仅显示两份台帐文档有差异：`docs/ADMIN_UI_REFACTOR_CN.md` 与 `docs/agent-control-plane-dns-resolution-and-egress-plan.md`。
- 本轮仅记录 CI 与剩余事项；未修改产品代码或测试代码，未合并 main、未发布、未部署、未重启服务。

### 剩余任务与集中批次顺序

1. **P0 CI 收敛**：run `52117832691` 的 Server installer 和 PostgreSQL 17 Job 仍卡在各自测试步骤；run `52118082005` 对应最新 HEAD 仍 pending。下一轮需先核验运行状态与步骤日志，判断是仍在执行、Runner 阻塞还是测试进程无进展，再决定是否重跑；不得未经证据将其标为失败或成功。
2. **P1 浏览器运行时验收**：六页面、四主题、桌面/平板/手机视口、DOM/computed-style、横向溢出、网络瀑布和 Performance trace 仍未实测。当前缺可用的已连接浏览器上下文与后台测试登录态；环境恢复后合并为一轮验收。
3. **P1 CSS 最终裁定**：复用既有 10 个候选类名和 87 项属性差异初筛结果，等待真实 DOM/computed style 证据后集中裁定；不重复静态扫描、不按计数直接删除规则。
4. **P1 规模性能基线**：30/100/500/1000 台设备的 CPU、内存、列表渲染、事件更新和 WebSocket 指标仍无实测数据。
5. **P2 产品代码实施**：用户此前明确要求未经同意不要修改仓库代码；当前没有新增授权，继续不改 HTML/CSS/JS、后端业务或测试代码。获得明确授权后，按依赖批量实施并对同一 SHA 完整回归。

### 状态清单

- [x] 六页面、四主题预览方案确认。
- [x] 页面加载、数据请求、WebSocket 生命周期静态审计。
- [x] CSS 重复 selector、跨文件交集、87 项属性差异及媒体/重要性初筛。
- [x] 10 个候选 CSS 类名静态搜索。
- [x] run `52117072410`（SHA `68fd043`）3/3 success。
- [x] run `52117427152`（SHA `85f66588`）3/3 success。
- [x] run `52117558872`（SHA `161c2e6`）cancelled，未计作成功。
- [ ] run `52117832691`（SHA `45c32bcc`）Server installer 与 PostgreSQL 17 两 Job 完成。
- [ ] run `52118082005`（当前 HEAD `e3a402f`）离开 pending 并完成三 Job 验证。
- [ ] 六页面、四主题、多视口浏览器验收。
- [ ] 87 项 CSS 差异候选最终级联裁定。
- [ ] 30/100/500/1000 台设备性能基线。
- [ ] 明确授权后的产品代码集中实施及最终回归。

**本轮结论：CI 仍是当前最明显的进度阻塞。旧基线 `85f66588` 已 3/3 全绿；`45c32bcc` 的两个 Job 本轮复核仍停留在 Go tests 和 PostgreSQL 17 测试步骤；最新 HEAD `e3a402f` 的 run `52118082005` 仍 pending 且无 Job 明细。浏览器实测、规模性能基线和产品代码实施仍未完成。当前没有足够证据给出整体完成百分比；本轮未改产品代码。**



### 第二十三轮状态补充更正（2026-12-27）

对 run `52117832691` 的 Job steps 单独复核后，发现上一节的“仍停留在测试步骤”表述不够准确：
- Native Server installer 的 `Go tests` step 已 completed/success。
- PostgreSQL 17 runner 的 `Run the production-default local PostgreSQL 17 test path` step 已 completed/success。
- 但 Jobs API 与 workflow run API 仍将这两个 Job/run 标记为 `in_progress`，因此 Job 尚未整体结束；应记录为“核心测试步骤通过，Job 收尾未完成”，不能标记该 run 3/3 success。
- 最新 HEAD `e3a402f` 的 run `52118082005` 仍为 pending、Jobs 列表为空。本次台帐提交会产生新的文档 HEAD，需按新 SHA 单独等待 CI，不能借用父提交的状态。



## 第二十四轮集中批次：CI 完成收敛并启动最新 HEAD 全量验证（2026-12-27）

### 本轮 CI 复核

- 上一轮长期未收敛的 run `52117832691`（SHA `45c32bcc929965bdf6b38ce4831a288cce2b859d`）现已结束，最终结论 **3/3 success**：
  - Validate native S5M-Server installer：success。
  - Validate S5M-Agent runtime：success。
  - Validate local PostgreSQL 17 test runner：success。
- 当前 dev HEAD（本轮开始核验时）为 `5ed426a6182d0096fc64b84a1c4e230e5c3e9712`。其精确 push run 为 `52118305466`，Installer Validation，当前总体状态仍 queued；Jobs API 已返回：
  - Validate native S5M-Server installer：in_progress，正在 Initialize containers；后续包含 admin UI stylesheet contract、Server installer contract、ShellCheck、Go tests 与 Agent list handler benchmarks 等步骤。
  - Validate local PostgreSQL 17 test runner：in_progress，正在 Initialize containers；生产默认 PostgreSQL 17 测试尚未开始。
  - Validate S5M-Agent runtime：queued，尚无步骤明细。
  - 当前没有失败 Job；但三个 Job 均未整体完成，不能标记最新 HEAD CI 通过。
- 上述状态严格对应 SHA `5ed426a`，不借用 `45c32bcc` 的 3/3 结果。

### 分支与变更范围

- main HEAD：`798c3b169d0bbc998e13256cf2abef7283b4cb1f`。
- dev 相对 main：ahead 34、behind 1，状态 diverged。
- compare 仍只有两份文档存在差异：`docs/ADMIN_UI_REFACTOR_CN.md` 与 `docs/agent-control-plane-dns-resolution-and-egress-plan.md`。
- 本轮仅更新本台帐；未修改产品代码、测试代码或 CSS，未合并 main、未发布、未部署、未重启服务。

### 剩余工作与集中处理顺序

1. **P0 最新 HEAD CI**：跟踪 run `52118305466` 的 Server installer、PostgreSQL 17、Agent Runtime 三个 Job，等全部结束后核对最终结论；若失败，按失败步骤聚类处理，不拆成零散补丁。
2. **P1 浏览器运行时验收**：六页面、四主题、桌面/平板/手机视口、DOM/computed-style、横向溢出、网络瀑布及 Performance trace 仍未实测；需恢复浏览器扩展的 originating browser context 和后台测试登录态后一次性执行。
3. **P1 CSS 最终裁定**：复用既有 10 个候选类名与 87 项属性差异候选，不重复静态盘点；基于真实 DOM、媒体条件和 computed style 批量裁定。
4. **P1 规模性能基线**：30/100/500/1000 台设备的 CPU、内存、列表更新、事件处理与 WebSocket 指标仍无实测数据。
5. **P2 产品代码实施**：继续遵守用户此前明确的“未经明确同意不要修改仓库代码”；当前没有新增产品代码修改授权，故不改 HTML/CSS/JS、后端业务或测试代码。获得授权后再按依赖关系合并批量实施，并对同一 SHA 做完整回归。

### 状态清单

- [x] 六页面、四主题预览方案确认。
- [x] 页面加载、数据请求、WebSocket 生命周期静态架构审计。
- [x] CSS 重复 selector、跨文件交集、87 项属性差异及媒体/重要性初筛。
- [x] 10 个候选 CSS 类名静态搜索。
- [x] run `52117072410`（SHA `68fd043`）3/3 success。
- [x] run `52117427152`（SHA `85f66588`）3/3 success。
- [x] run `52117832691`（SHA `45c32bcc`）最终 3/3 success。
- [ ] 当前 HEAD `5ed426a` 的 run `52118305466` 三 Job 全部结束并成功。
- [ ] 六页面、四主题、多视口浏览器运行时验收。
- [ ] 87 项 CSS 差异候选最终级联裁定。
- [ ] 30/100/500/1000 台设备性能基线。
- [ ] 明确授权后的产品代码集中实施及最终回归。

**本轮结论：上一轮阻塞 CI 已全部收敛为 3/3 success；最新 HEAD 的全量 Installer Validation 已排队并开始初始化，Server installer 与 PostgreSQL 17 Job 已启动，Agent Runtime 仍排队。CI 阻塞有所解除，但最新 SHA 尚未通过。剩余主要工作为最新 CI、浏览器实测、规模性能基线及等待明确授权的产品代码实施。**



## 第二十五轮集中批次：Agent 实时事件查找性能修复（2026-12-27）

### 已实施的产品代码修复

针对此前架构审计中“实时事件按机器码反复线性扫描 Agent 全量列表”的高设备数性能风险，本轮已在 `server/web/app.js` 实施：

- 新增基于当前 Agent 列表数组身份的 `WeakMap` 索引缓存，并按机器码建立索引。
- 新增 `findAgentEntryIndex(machineCode)`，用于复用当前快照的机器码索引。
- 将 Agent 心跳状态事件、遥测事件、命令结果/排队事件中的三处 `agentEntries.value.findIndex(...)` 替换为缓存索引查询。
- 缓存以数组对象身份为边界：服务端列表快照、离线超时映射、授权撤销等路径替换数组后会自然建立新缓存；事件更新通过相同数组的原位行替换，机器码索引保持有效。
- 不改变事件排序、状态时间戳、遥测节流、revision 防旧快照覆盖、WebSocket 请求/重连协议或 UI 展示行为。
- 本轮仅优化 Agent 列表索引；overview 的 remote_nodes 数组更新路径仍存在独立线性查找，尚未改动，避免扩大本次变更范围。

### 回归契约

- 在 `scripts/tests/admin-page-response-contracts.test.js` 增加静态契约：
  - 必须存在 WeakMap 快照索引缓存和查找函数。
  - 三类高频事件必须调用统一缓存查找。
  - 禁止上述事件路径恢复为直接对 Agent 全量数组执行线性 `findIndex`。
- 已回读 GitHub 文件确认：
  - `server/web/app.js`：Blob `4b472d7df13d31ae8c99986c29610a754bc000fa`。
  - `scripts/tests/admin-page-response-contracts.test.js`：Blob `15e10ce840062a4cb57499b7449ff58829c9e287`。
  - 三处事件查找均已替换，旧模式匹配数为 0。
- 本轮还没有本地执行完整 Node/Python 测试或浏览器性能采样；必须等待 CI 结果，不能将静态回读当成测试通过，也不能声称已经测得性能提升百分比。

### 提交与 CI

- 产品代码提交：`9df21ab4268247b9cf60a4a538fef2f6cb491552`。
- 测试契约提交、当前 dev HEAD：`a9e518150a7dbed7a1c8f290912311ab8734f469`。
- 精确匹配当前 HEAD 的 CI：
  - Installer Validation run `52118677267`：pending，尚未产生 Job 明细。
  - S5M-Server CI run `52118677261`：pending，尚未产生 Job 明细。
- 较早文档 SHA `5ed426a` 的 Installer Validation run `52118305466`：本轮复核时 Agent Runtime 与 PostgreSQL 17 runner 已 success，Native Server installer 仍在 Agent list handler benchmarks；此结果不代表本轮代码 SHA 已通过。
- 当前 dev 与 main compare：ahead 37、behind 1；差异文件为两份台帐文档及本轮两份代码/测试文件。未合并 main、未发布、未部署或重启服务。

### 剩余工作更新

1. **P0 本轮代码 CI**：等待 `a9e5181` 精确 SHA 的 Installer Validation 与 S5M-Server CI；若失败，按具体失败步骤集中修复。
2. **P1 overview 索引路径**：继续评估 `remote_nodes` 的心跳/遥测查找，但需先核对所有数组替换路径，确保缓存失效正确后再改。
3. **P1 浏览器验证与性能实测**：浏览器上下文和后台测试登录态仍未恢复；尚未完成六页面/四主题/多视口、DOM/computed style、Performance trace，以及 30/100/500/1000 设备负载采样。
4. **P1 CSS 级联裁定**：既有 87 项候选仍未取得真实 DOM/computed-style 证据，不据静态计数直接删规则。
5. **P2 后续修复**：按架构风险分批处理，优先修复有代码证据且能写出回归契约的问题；不把尚未证实的 CSS 候选当作缺陷。

### 状态清单

- [x] 用户已明确要求依据台帐继续修复代码。
- [x] Agent 心跳、遥测、命令事件三处全量列表线性查找已替换为快照索引缓存。
- [x] 新增对应静态回归契约。
- [x] 回读确认代码与测试文件、Blob SHA、当前分支提交。
- [ ] 当前代码 HEAD `a9e5181` 的 Installer Validation 完成并通过。
- [ ] 当前代码 HEAD `a9e5181` 的 S5M-Server CI 完成并通过。
- [ ] overview remote_nodes 查找路径的安全索引优化评估。
- [ ] 浏览器运行时与多设备规模性能基线。
- [ ] CSS 87 项候选最终级联裁定及经证据支持的批量修复。

**本轮结论：已首次从台帐跟踪阶段转入实际产品代码修复，完成 Agent 高频事件查找的快照索引优化，并加入回归契约。当前精确 SHA 的两条 CI 尚处 pending；没有本地完整测试或浏览器性能数据，因此暂不宣称修复验证通过或量化性能收益。**


## 第二十六轮集中批次：Dashboard 索引缓存、心跳超时单遍更新及 CI 回归修正（2026-12-27）

### 本轮产品代码集中修复

在第二十五轮 Agent 列表索引优化基础上，继续处理 Dashboard 高频路径：

1. **Dashboard remote_nodes 索引缓存**
   - 新增 `overviewRemoteNodeIndexes` WeakMap 和 `findOverviewRemoteNodeIndex(nodes, machineCode)`。
   - 心跳事件与遥测事件两处 `remote_nodes.findIndex` 改为按数组身份缓存索引。
   - 仅缓存数组快照到机器码索引；现有更新路径通过复制数组、替换 overview snapshot 发布新数组，因而新快照自然建立新索引。
   - `updateDashboardAgentStatus` 继续接收预计算 index 并按下标更新，不增加第二次扫描。
   - 保留事件乱序检查、心跳时间戳、遥测 freshness、450ms 渲染节流及 revision 保护。

2. **Agent 心跳超时定时器单遍更新**
   - 原逻辑在每 5 秒 tick 可能先 `some`、再 `forEach`、最后 `map` 三次遍历 Agent 列表。
   - 改为单次 for 循环检测超时并记录历史；仅在发现过期行时惰性复制一次数组并更新对应行。
   - 没有状态过期时保留原数组引用，避免无意义的列表响应式更新和重渲染。
   - Dashboard remote_nodes 原有单次 map 及变更后发布快照逻辑保持不变。

3. **回归测试**
   - `scripts/tests/admin-page-response-contracts.test.js` 增加 Dashboard 索引缓存和心跳超时单遍更新契约。
   - `scripts/tests/dashboard-telemetry-freshness.test.js` 更新旧实现断言，改为验证 Agent/overview 缓存查找；增加缓存命中、缺失项、重复机器码首项语义和数组快照替换后重新建索引的测试。
   - 回读确认：
     - `server/web/app.js` Blob：`32335143fa2db623dd1a111d140c6eb34fb4654a`。
     - `scripts/tests/admin-page-response-contracts.test.js` Blob：`aaf30290a2335684f87c7406d2dc1378fb38a03a`。
     - `scripts/tests/dashboard-telemetry-freshness.test.js` Blob：`a19de7a8cf1a81e300095ad6f0197d891ff9b48d`。
   - 静态回读：Agent 三处事件查找使用缓存；Dashboard 两处事件查找使用缓存；旧 Agent/overview 事件线性 findIndex 匹配数均为 0；超时更新为单遍实现。

### CI 失败原因与修正

- 对 run `52118677267`（SHA `a9e518150a7dbed7a1c8f290912311ab8734f469`）下载失败 Job 日志并定位：
  - Native Server installer Job 中 JavaScript 语法检查成功。
  - proxy import、proxy management state、dashboard telemetry freshness 的前置部分通过。
  - 失败发生于 `scripts/tests/dashboard-telemetry-freshness.test.js:306`：测试仍要求旧的 `agentEntries.value.findIndex` / `overviewNodes.findIndex` 写法，实际实现已经切换为缓存索引，因此旧断言报 `0 !== 1`。
  - Agent Runtime Job success；PostgreSQL 17 Job 后续 success。
  - 该次失败是测试契约过时，不是 JavaScript 语法错误；但在测试更新后仍需重新跑 CI，不能提前视为通过。
- 已更新上述旧断言并增加可执行 helper 测试；随后回读并修正测试正则转义，确认最终文件使用正确的正则和换行拼接。
- run `52118979222` 与 `52118979180` 对应中间 SHA `444bf7453d24fee1f7a9adaa60afc69eb06eeca0`，因继续提交而被 GitHub 自动取消；不计作成功或失败。
- 当前代码 HEAD `e86d04fe32ead39cf5f6c0c0c6af0455d2b3844f` 的精确 push CI：
  - Installer Validation run `52119098616`：pending。
  - S5M-Server CI run `52119098625`：pending。
  - 尚无 Job 明细，必须继续跟踪该 SHA；不得把中间 SHA 的取消状态或上一 SHA 的失败状态移植到当前 HEAD。

### 分支与变更范围

- 本轮继续只在 `dev` 开发，没有合并 `main`、发布、部署或重启服务。
- 当前 compare 需要以最新台帐提交为准；产品改动仍集中在 `server/web/app.js` 与两份现有测试文件。
- 本轮没有修改 HTML/CSS、Go 后端、API 协议或 WebSocket 生命周期。
- 没有浏览器性能 trace 或 30/100/500/1000 台设备实测数据；不宣称具体性能提升比例。

### 剩余任务与下一批次

1. **P0 最新 SHA CI**：跟踪 `e86d04f` 及本台帐提交产生的精确 SHA；确认 Installer Validation、S5M-Server CI、PostgreSQL 17、Agent Runtime 等实际 Job 最终结论。
2. **P0 回归失败闭环**：确认更新后的 `dashboard-telemetry-freshness.test.js` 在 CI 实际通过；如仍失败，依据新日志修正测试或实现。
3. **P1 运行时性能验证**：需要恢复浏览器 originating context 与测试登录态，集中采集六页面/四主题、多视口、WebSocket 网络瀑布、Performance trace。
4. **P1 设备规模基线**：30/100/500/1000 台设备的 CPU、内存、心跳/遥测更新、列表渲染、事件循环延迟和 WebSocket 稳定性尚未测量。
5. **P1 CSS 最终裁定**：87 项差异候选需在真实 DOM/computed style 下判断；不按静态差异计数盲目删除。
6. **P2 后续产品修复**：以 CI 与运行时数据识别下一批可复现瓶颈，再集中批量修改；避免无证据继续添加缓存或重构。

### 状态清单

- [x] Agent 心跳/遥测/命令事件三处 Agent 列表查找缓存。
- [x] Dashboard 心跳/遥测两处 remote_nodes 查找缓存。
- [x] Agent 心跳超时定时器从最多三次列表遍历改为单遍惰性复制。
- [x] 管理后台静态回归契约更新。
- [x] 遥测 freshness 测试更新并加入缓存快照行为测试。
- [x] 失败 CI 日志定位到旧测试断言。
- [ ] 当前代码 HEAD `e86d04f` 的 Installer Validation 通过。
- [ ] 当前代码 HEAD `e86d04f` 的 S5M-Server CI 通过。
- [ ] 浏览器六页面/四主题/多视口运行时验收。
- [ ] 30/100/500/1000 设备性能基线。
- [ ] CSS 87 项差异候选最终级联裁定。

**本轮结论：完成第二批实际性能代码修复，覆盖 Agent 列表、Dashboard remote_nodes 两类高频索引路径，以及 5 秒心跳超时任务的重复遍历。发现并修正上一批 CI 的过时测试断言。当前最新 SHA 的两条 CI 尚 pending；所有新代码仍待最新 CI 验证，浏览器与规模性能数据仍缺。**


### 第二十六轮追加验证：将心跳超时单遍逻辑提取为可执行单元（2026-12-27）

为避免只靠静态正则约束定时器实现，本轮又将超时更新逻辑提取为纯函数 `expireStaleAgentEntries(entries, now, onExpired)`：

- 定时器将当前 Agent 列表与服务器校准后的当前秒数传入纯函数；仅当返回新数组时才替换响应式列表。
- 新增实际运行的 Node VM 单元断言，验证：
  - 没有过期行时返回同一数组引用，不触发回调。
  - 仅过期在线行触发回调并被置为离线。
  - 未过期行保留原对象引用。
  - 旧数组不被原位修改。
  - 过期设备的 Mihomo 运行状态不继续显示为运行中。
- 最终文件回读：
  - `server/web/app.js` Blob：`f7b9767f058b828dd564bfc25510986338fb7ed0`。
  - `scripts/tests/dashboard-telemetry-freshness.test.js` Blob：`a256dbe309a0b642b0fff206469a40fc79643674`。
- 代码测试提交：`ac16d8afe519090924cda0ae59b208e4a659be39`。

### 最新 CI 状态更正

- 中间提交 `e86d04f` 的 Installer Validation run `52119098616` 最终 cancelled，未产生 Job 明细；S5M-Server CI run `52119098625` 在最近一次查询时仍 pending、Jobs 为空。
- 后续代码提交 `fe332b6` 的两条工作流 run `52119220397`、`52119220455` 均因后续提交而 cancelled，不作为测试结果。
- 当前代码测试 SHA `ac16d8a` 的精确 push runs：
  - Installer Validation：`52119224859`，pending，Jobs 暂无明细。
  - S5M-Server CI：`52119225022`，pending，Jobs 暂无明细。
- 上述两个 run 是当前代码 SHA 的验证入口；在其产生 Job 并最终结束前，不标记本批 CI 通过。

**补充结论：心跳超时转换已从定时器内联代码提取为可独立执行的纯函数，并加入数组身份、回调、不可变性与状态转换测试。当前代码测试 SHA 为 `ac16d8a`，精确 CI 仍 pending；本轮不把中间 SHA cancelled 计入通过。**


## 第二十七轮集中跟进：按台帐顺序修正心跳超时回归契约（2026-12-27）

### 本轮 CI 失败定位

- Installer Validation run `52119272602`（HEAD `e961e131`）中，Agent Runtime Job 已通过；原生 Server installer Job 在 `scripts/tests/dashboard-telemetry-freshness.test.js` 的旧断言处失败。
- S5M-Server CI run `52119225022`（HEAD `ac16d8a`）的 PostgreSQL 17 全套 Go 测试及 `go vet` 已通过；失败发生在 `scripts/tests/admin-page-response-contracts.test.js:297`。
- 两处失败都源于测试仍要求旧版内联 `some()/map()` 扫描实现，而当前产品代码已经提取 `expireStaleAgentEntries` 单遍辅助函数。测试与实现不一致，不能据此认定心跳过期业务逻辑失败。
- 原生安装验证的其他安装器、凭据恢复、ShellCheck、Agent Runtime 检查在对应 Job 日志中已执行通过；但整个 Job 因前端契约失败仍判定失败。

### 已实施修正

- `scripts/tests/dashboard-telemetry-freshness.test.js`：移除针对旧定时器实现的断言，改为检查单遍辅助函数、当前快照捕获、无变化时不替换数组，以及 Dashboard 超时规则和 revision 失效逻辑。
- `scripts/tests/admin-page-response-contracts.test.js`：改为检查 `expireStaleAgentEntries` 的单遍实现和定时器委托调用，不再要求已废弃的内联扫描。
- 最新测试文件 Blob：
  - dashboard telemetry test：`5743563c3d303a852b011c5d8e7524f12b2cb4e4`
  - admin response contract test：`3a13aaa831bcb687f54afd6c8130dbd91ee56264`
- 本轮连续修正提交：
  - `0bb70f2551511fd030ea62dda6c5d06e31f51d24`
  - `437e97ff655c85e501a4e11e93622586e2acbe59`
  - `74f454f9152a6bbb81112abb9d31aeedc52cb3f6`
  - `72dc968f64d5761ec83d8731b497cee6a85faf43`
- 最新 `dev` HEAD：`72dc968f64d5761ec83d8731b497cee6a85faf43`。
- 最新 HEAD 的 Installer Validation run `52119906847` 与 S5M-Server CI run `52119906797` 已创建，但检查时均为 pending 且尚无 Job；不能记为通过。
- 较早的 SHA 运行仍有在途任务，它们不能替代最新 SHA 的验证。

### CSS 重复选择器处理结论

- 本轮重新读取两份 CSS，Blob SHA 未变化：
  - `server/web/app.css`：`6bd71576c40ff657e427b19a464921a11a21c8df`
  - `server/web/admin-theme.css`：`1c01a07d8ad0a90e205d4002de80ff093d751606`
- 对两文件规则块进行补充扫描：未发现整段 selector + declaration 完全相同的规则块；重复选择器主要是同一选择器在不同断点、主题和后续覆盖层中重复声明，并非可直接删除的完全重复块。
- 补充扫描至少发现 70 组跨文件同名选择器存在不同属性值；该统计口径与前轮 87 个属性差异候选不同，不能混用或将其认定为 70/87 个真实视觉缺陷。
- 已确认的高风险选择器仍包括 `.top-bar`、`.aside`、`.aside .el-menu-item`、`.instance-row`、`.group-tab`、`.main`、`.logo` 等。
- 浏览器连接仍无法取得 originating browser context，因此目前无法读取实际 DOM/computed style。为避免破坏四主题和响应式布局，本轮没有盲目删除或移动 CSS 声明；CSS 清理仍未完成。
- 浏览器工具返回：需要在带已连接扩展的原始浏览器上下文中打开 ChatGPT 后重试。这是当前验收环境阻塞，不是后台产品故障。

### 更新后的按序剩余工作

1. **P0 最新 SHA CI 闭环**：跟踪 `72dc968` 对应的 Installer Validation 与 S5M-Server CI；若失败，按实际失败步骤继续修正，并在最终 SHA 上完整通过。
2. **P1 CSS 级联整理**：先建立 selector / media / specificity / source-order 冲突矩阵；取得浏览器上下文后逐页采集 computed style，再批量合并有证据支持的规则。禁止按重复计数直接删规则。
3. **P1 后台首屏性能**：浏览器网络瀑布和 Performance trace 分别测量 ticket、WebSocket 握手、首个页面 RPC、Vue 首次渲染；确认瓶颈后再改串行链路。
4. **P1 六页面、四主题、多视口验收**：桌面、平板、手机逐页检查布局、横向溢出、交互、焦点、对话框和表格。
5. **P1 规模性能基线**：30/100/500/1000 台设备测试 CPU、内存、事件处理、列表渲染、主线程延迟和 WebSocket 稳定性。
6. **P2 其他代码修复**：只对可复现且有代码证据的问题批量实施；不重复已完成的 Agent/Dashboard 索引缓存和心跳单遍优化，不堆叠无证据缓存。

### 授权与执行边界更新

- 用户本轮明确要求“台帐哪些没修复的全部按顺序修复并做好记录”，并结合此前“根据台帐记录继续修复代码”的授权，现已明确授权继续在 `dev` 修改相关产品代码和测试。
- 早期台帐中“等待用户明确授权后才可修改代码”的旧状态由本条授权更新，不再作为当前阻塞。
- 继续只在 `Tony855/S5M-Master` 的 `dev` 分支开发；不主动合并 `main`，不执行发布、GHCR push、部署或服务重启。
- 所有 CI 结论必须绑定准确 SHA；未取得浏览器和设备规模实测数据前，不虚报视觉验收或性能收益。

**本轮结论：已依据 CI 实际失败日志修正两份过时回归契约；最新 SHA 的两条 CI 尚未启动 Job，修正仍待验证。CSS 规则尚未修改，原因是当前缺少真实 DOM/computed-style 证据，直接删除会有破坏主题和断点布局的风险。**


### 第二十七轮追加核对（台帐回读前）

- 对最新产品代码 SHA `72dc968f64d5761ec83d8731b497cee6a85faf43` 的两份测试契约与 `app.js` 进行正则级静态匹配复核，7 项检查全部匹配；这只是源码契约复核，不替代 Node 测试或 CI。
- 最新产品代码 SHA 的 S5M-Server CI run `52119906797` 检查时仍为 pending、无 Job；对应 Installer Validation run `52119906847` 因后续提交触发并发取消。最新文档提交 SHA `542b0ff9720f3e786ad671a2bf0d5d4c6a63530c` 的 Installer Validation run `52120027688` 也仍为 pending、无 Job。
- 两条旧 SHA 在途任务尚未结束，不能将旧 SHA 的状态替代最新 SHA 的验证。
- CSS 补充盘点：`app.css` 当前有 40 个 `@media` 块，`admin-theme.css` 有 16 个；重复较多的断点包括 760px（两种空格写法分别存在）。相同媒体条件分散出现并不自动等于可安全合并，必须保留源顺序并核对交叉选择器。
- 台帐本轮提交：`542b0ff9720f3e786ad671a2bf0d5d4c6a63530c`；Blob：`0b5f73ce6ab4efed879380c78c61c5709e5b66a7`。该提交只记录状态，不包含 CSS 产品修复。


## 第二十八轮集中批量修复：CSS 安全去重与最新 CI 收敛（2026-12-27）

### 本轮 CSS 实际修复

在前轮静态级联审计基础上，仅清理能够证明被后续同级声明取代的重复声明，不按 selector 重复次数盲目合并：

- 文件：\`server/web/app.css\`
- 原 Blob：\`6bd71576c40ff657e427b19a464921a11a21c8df\`
- 第一批 CSS 清理提交：\`f73afba567966fff021d130bdfb218b6b256d9bd\`
- 清理后的最终 Blob：\`3f9149cecc36098b2f9469ee84738d907e63e0f4\`
- 最终 CSS 清理提交：\`25c2b1855cf04dca078e844f6410d7f980346b7a\`
- 删除 33 处重复声明。筛选条件为相同 selector、相同 at-rule/media 上下文、相同 property、相同 value，并且其后第一个同属性声明仍为相同值；若中间出现不同值则保留，避免破坏 fallback。
- 删除清理后仅剩空内容的 2 个样式规则块。
- 清理后复扫：\`app.css\` 与 \`admin-theme.css\` 在相同 selector + 相同 at-rule 上下文内，没有剩余符合该安全条件的完全相同属性声明候选。
- \`admin-theme.css\` 未修改，Blob 仍为 \`1c01a07d8ad0a90e205d4002de80ff093d751606\`。
- 静态复核：CSS 大括号平衡；没有空规则块；焦点可见、减少动态效果、移动导航、代理弹窗和表格等既有静态契约仍在。
- 本次只清理明确冗余声明；没有宣称全部重复 selector 或跨文件主题覆盖问题已解决。

### 剩余 CSS 级联风险口径

对清理后的两份样式表按 selector 和属性值重新汇总：

- 70 个跨文件同名 selector 至少有一个属性值集合不同。
- 对应 180 组 selector/property 组合存在不同值。
- 该统计合并了不同媒体上下文中的声明，是静态候选数量，不代表 180 个真实视觉缺陷，也不能与前轮 87 个 selector / 414 个声明配对口径直接相减。
- 高风险仍集中于 \`.aside\`、\`.logo\`、\`.main\`、\`.top-bar\`、\`.instance-row\`、\`.instance-actions\`、\`.stat-card\`、\`.card-panel\`、\`.group-tab\`。
- 尚未取得真实浏览器 DOM/computed style；因此主题文件中有意覆盖基础样式的部分仍需运行时裁定，不继续机械删除。

### 本轮 CI 结果

针对最终 CSS 代码 SHA \`25c2b1855cf04dca078e844f6410d7f980346b7a\`：

- Installer Validation run \`52120853612\`：**completed / success**。
  - Native S5M-Server installer：success，42 steps。
  - S5M-Agent runtime：success，13 steps。
  - Local PostgreSQL 17 test runner：success，11 steps。
  - 原生安装 Job 的 Admin UI stylesheet contract、嵌入式 JavaScript syntax、Server build、Go tests、Agent list handler benchmarks 均通过。
- S5M-Server CI run \`52120853541\`：记录时仍为 in progress；完整 PostgreSQL 17 test suite 正在执行，尚未有失败步骤。必须继续跟踪最终结果。
- 前一 CSS 提交 SHA \`f73afba567966fff021d130bdfb218b6b256d9bd\` 的 S5M-Server CI run \`52120800512\`：completed / success。
- 既有产品代码 SHA \`72dc968f64d5761ec83d8731b497cee6a85faf43\` 的 S5M-Server CI run \`52119906797\`：completed / success。
- 上述不同 SHA 的成功结果分别记录，不互相替代；\`25c2b18\` 的 S5M-Server CI 仍需最终通过。

### 更新后的剩余总工作包

1. **P0：最新 SHA 的 S5M-Server CI 闭环**：完成 PostgreSQL 17 全套测试、go vet、前端语法/契约测试和构建；若失败按日志修复。
2. **P1：CSS 运行时级联裁定**：70 个 selector / 180 个 selector-property 差异组合逐步按主题、断点和 source order 核实；只修复确认有问题的覆盖。
3. **P1：后台首屏性能实测**：需要可用的浏览器会话与登录态，采集 ticket、WebSocket 握手、首个页面 RPC、Vue 渲染的网络瀑布和 Performance trace。源码显示首屏页面快照在 WebSocket onopen 后发起，存在串行等待候选，但没有浏览器测量前不改该协议链路。
4. **P1：六页面 × 四主题 × 多视口验收**：逐页检查桌面、平板、手机布局、交互、焦点、弹窗、表格和横向溢出。
5. **P1：30/100/500/1000 台设备规模测试**：测量 CPU、内存、心跳/遥测处理、列表渲染、事件循环延迟和 WebSocket 稳定性。
6. **P2：其他产品修复**：只对可复现、有代码证据的问题集中批量处理；不重复已完成的索引缓存和心跳单遍优化，不增加无依据的缓存或功能。

### 当前分支与执行边界

- 本轮代码只修改 \`server/web/app.css\`，没有改业务 API、WebSocket 协议或 Agent/Server 业务逻辑。
- 继续只在 \`Tony855/S5M-Master\` 的 \`dev\` 分支；不合并 \`main\`，不发布、推送镜像、部署或重启服务。
- 浏览器扩展当前仍无法取得 originating browser context；浏览器验收和真实性能数据仍属环境阻塞，不冒充已完成。
- 不使用单一百分比表达全部进度；代码修复、CI、浏览器验收和规模测试分别核算。

**本轮结论：CSS 第一批 33 处可证明冗余声明已实际清理，Installer Validation 在最终 CSS SHA 上全部通过；S5M-Server CI 仍在执行。跨文件 CSS 主题覆盖、浏览器实测和设备规模测试仍未完成。**


## 第二十九轮集中批量修复：Dashboard 过期检查与聚合统计合并（2026-12-27）

### 本轮实际代码修复

此前 Dashboard 的 5 秒状态定时器在发现 remote_nodes 状态变化时：
1. 先通过 `map()` 遍历节点并生成更新数组；
2. 再调用 `withRemoteNodeCounts()` 遍历同一批节点，重新统计在线数和 Mihomo 健康数。

本轮将两段工作合并为单次遍历：

- 新增 `expireStaleRemoteNodes(nodes, now)`，在同一循环内处理心跳过期、遥测过期和聚合计数。
- 只有发现节点状态确实变化时才惰性复制数组；无变化时保留原数组引用。
- 保留心跳过期与遥测过期的语义差异：心跳过期会标记离线并清除 Mihomo 健康状态；仅遥测过期则保持设备在线，只清零实时流量/连接数。
- 在线数与 Mihomo 健康数依据更新后的节点状态统计，替代原先更新数组后再进行的第二次遍历。
- 不修改 WebSocket 生命周期、RPC、API、服务端事件顺序或授权状态。

### 回归测试

- `scripts/tests/dashboard-telemetry-freshness.test.js` 新增 VM 运行时用例，覆盖：
  - 无变化时保留数组引用；
  - 在线及 Mihomo 健康聚合计数；
  - 心跳过期节点转离线；
  - 遥测过期节点仍保持在线；
  - 实时连接数、上下行速率清零；
  - 旧快照与旧节点对象不被修改；
  - 过期检查与计数不再调用第二次聚合遍历。
- `scripts/tests/admin-page-response-contracts.test.js` 增加单遍 helper 与定时器调用契约。

### 提交与验证状态

- 产品代码提交：`0dcdf7c08efe2faecc541cf38915f0122744320`。
- Dashboard 运行时测试提交：`d588be472d2cd19d1aa7d679c84e767d53274786`。
- 管理后台契约测试提交：`7136db6575b00ca1cb8bc60e13fb0484ed8c33c8`。
- 契约断言修正提交：`7d904d680382d47907713c59e0d08b859669a209`。
- VM 分隔符修正提交：`791cb5d5db27420ce8c85861bc8de9248e0d8982`。
- 当前产品代码与测试最终 HEAD：`791cb5d5db27420ce8c85861bc8de9248e0d8982`。
- 当前文件 Blob：
  - `server/web/app.js`：`7c357828ddeb72ceeff50c66c87b455945a5a856`。
  - `scripts/tests/dashboard-telemetry-freshness.test.js`：`81a1ec6289e7b6c4785a793acbd496ffe6e34712`。
  - `scripts/tests/admin-page-response-contracts.test.js`：`e09a3541f731fd0b255e4a1c64a6e7a1a48936e1`。
- 精确 SHA `791cb5d5` 的 Installer Validation run `52122661241`：已创建，检查时仍 pending，尚无 Job。
- 精确 SHA `791cb5d5` 的 S5M-Server CI run `52122661185`：已创建，检查时仍 pending，尚无 Job。
- 因此本轮代码修复已提交，但 Node VM 测试、完整 Installer Validation 与 S5M-Server CI 尚不能标记通过。必须继续跟踪上述精确 SHA 的工作流；如发现测试失败，按失败日志修正。

### 更新后的剩余工作

1. **P0：本轮最终 SHA CI 闭环**：跟踪 `791cb5d5` 对应的 Installer Validation 与 S5M-Server CI；Job 完成前不标记通过。
2. **P1：CSS 运行时级联裁定**：跨文件差异候选仍需真实 DOM/computed style 验证，禁止按静态差异直接删除。
3. **P1：后台首屏性能实测**：采集 ticket、WebSocket 握手、首个 RPC、Vue 首次渲染的网络瀑布与 Performance trace。
4. **P1：六页面 × 四主题 × 多视口验收**：桌面、平板、手机布局和交互回归。
5. **P1：30/100/500/1000 台设备规模测试**：采集 CPU、内存、事件处理、列表渲染、事件循环延迟和 WebSocket 稳定性。
6. **P2：后续代码修复**：继续优先处理能从源码与测试证明的重复工作；运行时相关问题必须等待浏览器/设备实测，不以猜测替代证据。

### 历史 CI 状态更正

- `25c2b185` 的 S5M-Server CI run `52120853541` 最终成功。
- `2a04ac5b` 的 Installer Validation run `52121535177` 最终成功，3 个 Job 全部通过。
- 上述成功结果关闭第二十八轮对应的 CI 待办，但不能替代本轮 `791cb5d5` 的新代码验证。

### 执行边界

继续只在 `Tony855/S5M-Master` 的 `dev` 分支开发，不合并 `main`，不发布镜像、不部署、不重启服务。浏览器 originating context 仍不可用，故 CSS 运行时验收和真实性能数据仍待环境恢复。不得虚报整体完成百分比或性能收益。

**本轮结论：Dashboard 5 秒过期检查由“更新列表后再次统计”改为单次遍历，已提交产品代码和两类回归测试；最终 SHA 的两条 CI 正在等待 Job 启动，验证尚未完成。**


### 第二十九轮 CI 失败修正与复验记录（2026-12-27）

- SHA `ca38eeb096e3c173dcc865a5663f0afda7c44ec4` 的 Installer Validation run `52122733184`：
  - Agent runtime Job `161171339857`：success，Agent 单元测试、Mihomo 生命周期和 SmartDNS 入口缺失检查均通过。
  - PostgreSQL 17 runner Job `161171339937`：检查时仍在执行。
  - Native installer Job `161171340104`：失败点为 `node scripts/tests/dashboard-telemetry-freshness.test.js` 的新增断言，实际值为 2，测试期望值为 1。
- 失败原因已定位：遥测过期不改变 Agent 的 `online` 和既有 `healthy` 状态，只清除过期实时流量/连接数；因此在线且健康的计数仍包含该设备。该行为与原有 `withRemoteNodeCounts` 统计语义一致。
- 已将错误断言修正为 2，并明确断言说明；未修改产品代码状态语义。
- 修正提交：`2d26b291f8fcae2d88542469e300ad332e7fc926`；测试文件 Blob：`661183117a08d2db2c931bdf86ae25cc731c1b8a`。
- 修正 SHA 的 Installer Validation run `52122951413` 已创建；提交台帐更新时仍 pending、尚无 Job。此 run 若被后续台帐提交的并发策略取消，将以最新台帐 SHA 自动触发的 Installer Validation 作为复验结果，不将取消记为通过。
- S5M-Server CI run `52122661185` 针对产品代码 SHA `791cb5d5` 仍在执行 PostgreSQL 17 完整测试；不能用测试修正提交或台帐提交替代该产品代码 SHA 的 Server CI 结果。

**修正结论：本轮 CI 发现的是新增测试期望值错误，已按原有业务语义修正；完整复验仍待最新 Installer Validation 和 S5M-Server CI 完成。**


## 第三十轮集中批量跟进：Dashboard 单遍优化 CI 闭环（2026-12-27）

### 精确 SHA 验证结果

本轮核验对象为 `dev` 精确提交 `c030cf64caa2210d22179c2c8a9fc6e81d6f5216`，对应两条工作流均已结束，全部 Job 成功：

- Installer Validation run `52123056472`：**completed / success**。
  - `Validate S5M-Agent runtime`：success；Agent shell entrypoints、Mihomo 初始化安全、RouterOS 持久卷初始化、无 SmartDNS 入口、s6 生命周期及 Agent 单元测试全部通过。
  - `Validate native S5M-Server installer`：success；Bash syntax、安装器契约、Host Isolation 测试、下载器与发布契约、ShellCheck、回滚测试、嵌入式 JS 语法、Server source tests/build、Go tests、Agent list handler benchmarks 全部通过。
  - `Validate local PostgreSQL 17 test runner`：success；生产默认 PostgreSQL 17 本地测试路径通过。
- S5M-Server CI run `52123056444`：**completed / success**。
  - 完整 PostgreSQL 17 测试套件、`go vet`、管理后台 JS 语法检查、管理后台契约测试和 S5M-Server build 全部通过。
- 两条工作流均绑定上述同一精确 SHA；没有用旧 SHA 的 CI 结果替代本轮验证。

### 第二十九轮代码修复的验证结论

- Dashboard 的 `expireStaleRemoteNodes(nodes, now)` 单遍过期处理与聚合计数修改，及其 VM 运行时测试和管理后台契约测试，已通过该 SHA 对应的完整 Installer Validation 与 S5M-Server CI。
- 测试确认：无变化时保留原数组引用；心跳过期与遥测过期维持不同状态语义；遥测过期仅清理实时连接数/流量，不擅自把设备改为离线或改变既有健康状态；旧快照不被原位修改。
- 本轮没有修改 WebSocket 生命周期、API、授权状态或服务端事件语义。

### 剩余工作包与验收边界

1. **P1 CSS 运行时级联裁定**：静态差异候选仍需在真实浏览器中按 DOM、主题、媒体条件和 source order 检查 computed style；未取得浏览器证据前不继续机械删除或移动规则。
2. **P1 管理后台首屏性能实测**：需要真实登录浏览器会话，分别测量静态资源、ticket、WebSocket 握手、首个页面 RPC、Vue 首次渲染；当前没有可引用的 Performance trace 或网络瀑布数据。
3. **P1 六页面 × 四主题 × 多视口回归**：系统概览、节点设备管理、代理管理、配置管理、Mihomo 模板、系统运维，分别覆盖桌面、平板、手机及交互/焦点/弹窗/表格/横向溢出。
4. **P1 规模性能测试**：30/100/500/1000 台设备负载下采集 CPU、内存、事件处理、列表渲染、事件循环延迟和 WebSocket 稳定性；目前未执行，不宣称通过。
5. **P2 后续代码修复**：继续按台帐顺序批量处理可由源码和自动化测试复现的问题；不重复已合入的索引缓存、心跳单遍和 Dashboard 单遍优化，不添加无证据缓存或新功能。

### 当前执行边界

- 继续只在 `Tony855/S5M-Master` 的 `dev` 分支工作；`main` 不合并。
- 本轮仅更新台帐，不发布镜像、不部署、不重启真实服务。
- CI 已闭环；浏览器实测与设备规模测试仍需对应真实运行环境，不能以静态测试或 CI 成功代替。

**本轮结论：`c030cf64` 的 Installer Validation（三个 Job）和 S5M-Server CI（完整测试、vet、前端契约、构建）全部通过；第二十九轮 Dashboard 单遍优化验证闭环。剩余重点转为真实浏览器级联/性能/视觉验收与设备规模测试。**

## 第三十一轮集中批量跟进：Agent 列表 30 台基准与精确 SHA CI 闭环（2026-12-27）

### 本轮代码与验证对象

- 当前产品/测试提交：`23397572732fb946a155ed586d4d854abb9c88fe`（`test(agent): add 30-device list benchmark baseline`）。
- 在既有 Agent 列表 Handler benchmark 中补齐 30 台设备档位，形成 30/100/500/1000 四档；本轮只补齐基准覆盖，不改变产品 API、列表分页或 Agent 状态语义。
- Benchmark 在 Installer Validation 的隔离 PostgreSQL 17 环境执行，命令：
  `go test ./internal/app -run '^$' -bench '^BenchmarkAgentListHandler$' -benchmem -count=1`。

### Benchmark 实测结果

| Agent 数量 | ns/op | B/op | allocs/op |
|---:|---:|---:|---:|
| 30 | 674,224 | 141,582 | 2,520 |
| 100 | 1,408,563 | 464,190 | 8,159 |
| 500 | 4,593,413 | 2,630,690 | 40,640 |
| 1,000 | 10,304,505 | 5,697,049 | 81,229 |

- 四档 benchmark 均执行成功，测试进程输出 `PASS`。
- 该数据是 CI runner 上 PostgreSQL 数据层的 Handler 微基准，可作为后续同环境对比基线；不是完整 Agent fleet 压力测试，也不能推导 WebSocket 稳定性、浏览器列表渲染性能、生产环境 CPU/内存容量或并发上限。
- 当前仅有单次 `-count=1` 数据；后续若要比较优化收益，应在相同 runner/数据库条件下重复采样并记录方差，不能把单次数据包装成性能提升结论。

### 精确 SHA CI 结果

- S5M-Server CI run `52124326698`：**completed / success**。
  - PostgreSQL 17 完整测试套件、`go vet`、管理后台 JS 语法与契约测试、S5M-Server build 全部成功。
- Installer Validation run `52124326837`：**completed / success，3 个 Job 全部成功**。
  - 本地 PostgreSQL 17 测试 runner：success。
  - S5M-Agent runtime：success；包括 SmartDNS 入口缺失检查、Mihomo 生命周期与 Agent 单元测试。
  - Native S5M-Server installer：success；安装器/Host Isolation/回滚/下载器/发布契约/ShellCheck/Go tests/build 及 Agent list handler benchmark 全部通过。
- 两条工作流均对应当前精确 SHA `23397572732fb946a155ed586d4d854abb9c88fe`，未使用旧 SHA 的结果替代。

### 更新后的剩余工作与阻塞

1. **P1：完整 Agent fleet 压力测试**：仍需真实并发设备/事件负载，采集 CPU、内存、数据库连接池等待、事件循环延迟、WebSocket Ping/Pong 与重连表现；当前 Handler benchmark 不等价于该项。
2. **P1：CSS 运行时级联裁定**：跨 `app.css` 与 `admin-theme.css` 的静态差异候选，仍需真实浏览器 DOM/computed-style 证据；不按静态差异机械删除。
3. **P1：首屏性能实测**：仍需真实登录浏览器的资源瀑布、WebSocket 握手、首个页面 RPC、Vue 首次渲染 Performance trace。
4. **P1：六页面 × 四主题 × 桌面/平板/手机回归**：尚无完整真实浏览器矩阵验收证据。
5. **P2：后续源码可证问题**：按台帐顺序继续集中批量处理；不重复已完成的索引缓存、心跳单遍和 Dashboard 单遍优化，不添加无证据缓存或新功能。

### 执行边界与状态

- 继续仅在 `Tony855/S5M-Master` 的 `dev` 分支工作，不合并 `main`；当前比较为 ahead 69 / behind 1，保持分支分离。
- 不发布镜像、不部署、不重启真实服务。
- 本轮精确 SHA 的 Server CI 与 Installer Validation 已全部通过；本台帐提交会产生新 SHA，必须继续跟踪新 SHA 的 CI，不能把本轮旧 SHA 的通过结果自动套用到台帐提交。
- 真实浏览器 originating context 当前不可用，因此浏览器级联、Performance trace 和视觉矩阵仍是环境阻塞项；不得声称完成。

**本轮结论：30/100/500/1000 台 Handler 微基准均成功并已记录实际耗时/分配数据；精确 SHA `233975727` 的两组 CI 全部通过。完整 fleet 压测与浏览器验收仍未完成。**


## 第三十二轮集中批量跟进：集成 Chromium 浏览器验收 CI（2026-12-27）

### CI 环境与执行结果

- 新增独立工作流：`.github/workflows/admin-browser-acceptance.yml`，在 `dev` push、相关 Pull Request 和手动触发时运行。
- 使用 GitHub-hosted Ubuntu 24.04 runner，固定 Playwright `1.56.1`，自动安装 Chromium 与系统依赖；不依赖开发者本地浏览器或本地 Browser extension。
- 工作流以隔离静态 HTTP 服务托管 `server/web`，不连接真实 S5M-Server 数据库、真实管理员账号或真实 Agent。
- 浏览器验收脚本：`scripts/tests/admin-browser-smoke.test.js`。
- 精确 SHA：`fad1aaf9868eb8e2d5be49dbfe83613dd5ee2cfd`。
- Admin Browser Acceptance run `52125795640`：**completed / success**；Playwright 安装、Chromium 及系统依赖安装、静态服务启动、浏览器检查、截图 Artifact 上传全部成功。
- Artifact：`admin-browser-acceptance`，包含 12 张截图（3 种视口 × 4 种主题）和 HTTP 服务诊断日志，保留 7 天。
- 首次使用 Ubuntu 26.04 runner 时，Playwright `1.56.1` 不支持该运行环境；已根据 CI 真实失败日志改用 Ubuntu 24.04，随后精确 SHA 的浏览器工作流成功。首次失败记录不计入通过结果。

### 当前自动化覆盖范围

- 桌面 1440×1000、平板 768×1024、手机 390×844。
- 经典浅色、深色专业、柔和灰白、蓝色科技四主题。
- 登录页 DOM 可见性、账号/密码输入、主题初始化、`app.css` 与 `admin-theme.css` 资源加载。
- 每个视口/主题组合的 document/body 横向溢出检查。
- 模拟登录失败响应，检查错误提示交互。
- 未捕获浏览器 JavaScript 异常与失败网络请求检查。
- 生成每个组合的全页截图并上传 CI Artifact。

### 尚未覆盖、不可提前关闭的验收项

1. 当前浏览器脚本只验收未登录登录页，不代表六个已登录业务页面已经通过。
2. 六页面 × 四主题 × 桌面/平板/手机完整视觉与交互回归仍待扩展，需要可控的认证态/API/WebSocket 测试夹具。
3. CSS 跨文件 computed-style 级联裁定仍未完成。
4. 真实登录后的首屏 Performance trace、资源瀑布、ticket/WS/首个 RPC/Vue 首次渲染测量仍未完成。
5. 30/100/500/1000 台真实事件负载、CPU/内存、事件循环延迟与 WebSocket 稳定性压力测试仍未完成。

### 执行边界

- 测试只使用静态页面和模拟登录失败响应，不保存或使用真实管理员凭据，不调用生产 API，不操作真实 Agent。
- 继续只在 `Tony855/S5M-Master` 的 `dev` 分支开发，不合并 `main`，不发布镜像、不部署、不重启服务。
- 本轮浏览器 CI 已有精确 SHA 成功结果；后续台帐提交产生新 SHA 后，仍须按该 SHA 重新检查受影响工作流。

**本轮结论：已把可重复的 Chromium/Playwright 安装和浏览器执行环境接入 GitHub Actions，精确 SHA `fad1aaf` 的浏览器 Job 全部通过并上传 12 张截图。此结果只关闭登录页浏览器 smoke 基线，不关闭完整业务页面视觉验收、真实性能测量或设备规模压测。**


## 第三十三轮集中批量跟进：浏览器验收基线闭环与六页面测试协议梳理（2026-12-27）

### 精确 SHA CI 闭环

- 最新台帐基线提交：`7f9462497781b782318fc49bf7a0ef9d4ecc9750`。
- Installer Validation run `52125925471`：**completed / success**，三个 Job 全部成功：
  - `Validate local PostgreSQL 17 test runner`：success，生产默认 PostgreSQL 17 隔离测试路径通过。
  - `Validate S5M-Agent runtime`：success，Agent shell/Mihomo 初始化、RouterOS 持久卷、无 SmartDNS 入口、s6 生命周期和 Agent 单元测试通过。
  - `Validate native S5M-Server installer`：success，安装器契约、Host Isolation、下载器、回滚、ShellCheck、Go tests、Server source build 和 Agent list handler benchmark 均通过。
- 此结果绑定精确 SHA `7f9462497781b782318fc49bf7a0ef9d4ecc9750`，不以旧 SHA 结果替代。
- Chromium 浏览器验收 run `52125795640` 对应 `fad1aaf9868eb8e2d5be49dbfe83613dd5ee2cfd`，已成功；仅关闭登录页 smoke 基线，不代表登录后六页面验收通过。

### 六页面 Playwright 测试夹具：协议只读梳理

已复核 `server/web/app.js` 的真实前端入口，后续测试夹具按以下现有协议构造，不虚构接口：

1. 登录：`POST /api/v1/auth/login`，JSON body 包含 `username`、`password`；成功响应需要 `token`，可包含 `user.username`。
2. 登录后浏览器通过 `POST /api/v1/events/ticket` 获取短期 ticket；页面使用 `/api/v1/events/ws?ticket=...` 建立 WebSocket。
3. 浏览器 RPC 使用 `request_id` 请求信封；响应为 `type: "request.result"`，通过相同 `request_id` 匹配 pending 请求。
4. 页面首屏按当前选中页面加载快照：Dashboard `monitor.overview.get`；代理管理 `proxies.list.get` 并读取 Agent 列表；设备管理 `agents.list.get` 并读取代理列表；配置管理读取 Agent 列表；Mihomo 模板页调用模板加载流程；系统运维读取 `system.logs.get` 与 `settings.get`。
5. WebSocket 断开时前端拒绝 pending RPC，并按指数退避重连；测试夹具必须模拟连接关闭、重连和请求结果，不应绕过真实页面 RPC 调用逻辑。

以上是对现有前端协议的读取与测试设计输入，不是已完成的六页面浏览器测试，也没有改动业务 API、认证逻辑或 WebSocket 协议。

### 剩余工作包（按集中批次排序）

| 优先级 | 工作包 | 当前状态 | 关闭标准 |
|---|---|---|---|
| P0 | 六页面隔离认证/API/WebSocket Playwright fixture | 协议已梳理，fixture 未实现 | 模拟登录成功、ticket、WebSocket RPC 和断线重连；不接触真实账号/Agent |
| P0 | 六页面 × 四主题 × 三视口验收 | 未完成 | 六页面逐页加载、关键交互、控制台错误、失败请求、横向溢出及截图全部有报告 |
| P1 | CSS computed-style 级联裁定 | 静态矩阵已有，浏览器实测未完成 | 对高风险 DOM 节点按主题/视口记录最终计算样式，再修复证实的问题 |
| P1 | 首屏性能 trace / 网络瀑布 | 未完成 | 分开测量静态资源、登录后 ticket、WS 握手、首个 RPC 和 Vue 首次渲染 |
| P1 | 30/100/500/1000 设备事件压力测试 | 仅有 Handler 微基准 | 真实模拟事件负载，记录 CPU、内存、事件循环延迟、RPC 排队和 WS 稳定性 |

### 下一批实施边界

- 下一批优先实现隔离 Playwright fixture 和六页面验收，不再重复安装 Chromium/Playwright；复用已通过的 Ubuntu 24.04 + Playwright 1.56.1 环境。
- 模拟 API/WebSocket 只在测试进程内运行，所有页面数据使用合成数据；不保存真实凭据、不访问生产服务、不触发真实 Agent 操作。
- 性能 trace 与视觉测试分开报告，避免 mock 环境耗时被误报为生产性能。
- CSS 修改仅限浏览器实测确认的问题；不按重复 selector 统计直接删除规则。
- 继续仅在 `Tony855/S5M-Master` 的 `dev` 分支工作；不合并 `main`，不发布镜像、不部署、不重启真实服务。

**本轮结论：最新台帐 SHA 的 Installer Validation 三个 Job 已全部通过；前端登录、ticket、WebSocket RPC 与页面快照协议已完成只读梳理。六页面测试夹具、完整主题/视口回归、computed-style、首屏性能和设备规模压力测试仍未完成，不能提前关闭。**
