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
