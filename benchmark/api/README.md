# Go HTTP 服务与 Python 对照

使用同一个提取包分别运行 Go 进程与 py-osr 的 FastAPI TestClient。Go 服务只依赖标准库，不需要 Python 环境、外部路由进程或网络数据源。已有部署未切换。可从[启动与请求示例](../../README.md#独立-http-服务)开始。

## 请求与响应

`map-platform/src/api/route.ts` 向相对路径 `/api/route` 发送 JSON，使用 `foot`、`bike`、`car`，指定 `direction=forward`、`routing=dijkstra`、`max=86400`，驾车还传 `uturn=false`。客户端按 `metadata` 读数，汇总全部 LineString 适配视野，非 2xx 返回空结果。回放复用这些字段，未修改客户端或代理。

| 方法和资源 | 输入 | 输出 |
|---|---|---|
| GET `/api/health` | 无 | `status`、`n_ways`、`n_nodes` |
| POST `/api/route` | `start` 与 `destination` 各含 WGS84 的 `lat`、`lng`，可选 `level` | GeoJSON FeatureCollection，`metadata.distance` 为米，`metadata.duration` 为秒 |
| POST `/api/levels` | `waypoints` 为西、南、东、北四个度数 | 降序楼层数组 |
| POST `/api/graph` | 同一矩形 | 相交道路的路口连线和完整几何，包含道路编号、方式与方向标志、速度和楼层 |
| POST `/api/platforms` | 同一矩形，可按 `level` 过滤 | 站台点或折线、名称与楼层 |

路线可选字段如下。

- `profile` 默认 `foot`，另支持 `wheelchair`、`bike`、`car`。步行默认 1.2 m/s，轮椅默认 0.8 m/s，`footSpeed` 取大于 0 且不超过 10 的数。与 Python 一样，轮椅显式传 1.2 会采用 0.8。步行可借用骑行道并加罚，轮椅排除台阶。
- `direction` 默认 `forward`，`backward` 从目的地走向起点。`routing` 只接受默认值 `dijkstra`。`max` 为 1 至 100000 的整数，默认 3600，路径总成本须严格小于预算。两点不足 8 米时沿用 Python 的直连特例，固定 60 秒，先于预算和匹配判断。
- `uturn` 默认 true，驾车在同一道路同一位置立即折返加 120 秒成本，false 关闭罚时。驾车读取限速和目的地道路罚时，骑行使用 4.2 m/s 基准速度。主路段使用提取包内的米数，通行偏好与罚时会使成本和用时不同。
- 每段 `geometry.coordinates` 为行进顺序的经纬度对。属性有 `level`、`osm_way_id`、`distance`、`cost`，Go 额外提供 `name`。无名道路返回空字符串。首末接入段和极短直连段的 ID 为 0，名称为空。接入段计入查询点到投影点的距离，再沿折线到首个路口，其耗时按成本计入。

## 服务边界

- 使用可信、只读且内部索引一致的格式 v1 提取包，启动时映射 NPY 数组、建立共享网格，搜索状态按请求分配。默认 `-concurrency 4`，路线和矩形查询共用名额，健康检查独立。单请求全部候选共用 `-expansions 250000`，搜索在展开时检查 20 秒期限和客户端取消。进程收到 SIGINT 或 SIGTERM 后最多等待 25 秒。
- JSON 错误含 `detail`。未知方式、方向或算法返回 400，匹配失败、不可达或超预算返回 404。参数验证失败返回 422 数组，Go 不复刻 Pydantic 的全部类型转换、字段位置和消息。请求体超过 64 KiB、矩形超过 256 个网格或 10 万条道路、图与站台输出超过 1 万要素或 10 万个原始折线点时返回 413。矩形须有序且坐标合法。
- 名额已满或达到展开上限返回 503，搜索超时或取消对应 504。额外的资源保护可能比 Python 更早结束请求。默认仅本机监听，支持跨域 JSON 和 OPTIONS，未提供鉴权、TLS 或 FastAPI 自动文档。

## 复现

使用 Linux amd64、Go 1.27.5 和相同的提取包。实测为 8,663,953 条 way、12,138,237 个节点，`manifest.json` SHA-256 为 `b2689327d320742ce665701a117c6c46e8bf1a0a9a49d2c93cfbed30be265690`。清单摘要用于识别版本，未逐一校验所有数组。仓库保存请求及摘要，不附带路网。

在模块根目录预设 `OSR_DATA`。实测两个终端处于同一半核 cgroup，CPU 配额每 100000 微秒允许 50000 微秒。以下命令限制 Go 并行度，复现计时还需要相同的 cgroup 配额。先运行测试并启动服务。

```sh
export GOMAXPROCS=1 GOFLAGS=-p=1
go test -race -run '^TestAPI' .
go run ./cmd/go-osr -data "$OSR_DATA" -listen localhost:18401
```

待健康检查就绪后，在模块根目录另一个终端回放。标准输出为 CSV，标准错误报告每组总墙钟时间与分位数。结束后可用 Ctrl+C 停止独立服务。

```sh
export GOMAXPROCS=1 GOFLAGS=-p=1
curl -fsS http://localhost:18401/api/health
go run ./benchmark/api -port 18401 > replay.csv
```

[参考请求和结果](python.jsonl)来自 py-osr 提交 `0052d8c`。如需重新采集，可在已安装该版本、NumPy 和 FastAPI TestClient 的 Python 环境中执行 `python benchmark/api/reference.py reference.jsonl`，输出文件须尚不存在。该脚本只用于离线对照。回放固定读取仓库中的 `python.jsonl`。

## 实测结果

[原始记录](results.csv) 中 `clients=0` 为首轮 30 个请求，26 项符合所检字段，4 项存在下述差异。其中 28 项 HTTP 状态相同。健康和楼层比较完整 JSON，图和站台分别核对 118 和 1 个要素，422 核对错误数组，其余常规错误核对状态与消息。成功路线检查首尾、相邻段连续性、距离之和、时长、段数、道路 ID 序列与主路段坐标。几何摘要按路段顺序写入小端 uint32 点数和小端 float64 经度纬度对，再取 SHA-256。首末虚拟段不计入该摘要。路名额外检查 bj01 驾车首个有名段为太平庄中街。

[北京样本](../routes.csv)中 bj01、bj03、bj04、bj08 各测三种客户端方式。12 条中 9 条的距离、时长、段数、主路 ID 与主路几何全部相同。其余三条涉及方式禁行。

| 请求 | Python | Go | 回放标记 |
|---|---|---|---|
| bj03 骑行 | 679 m，159 s | 404 | access-404 |
| bj03 驾车 | 679 m，209 s | 404 | access-404 |
| bj08 骑行 | 4370 m，1046 s | 5321 m，1271 s | access-detour |
| bj01 反向骑行 | 541 m，146 s | 541 m，146 s，逐段方向修正 | reversed-lines |

- Python 的 `build_profile_edges` 在骑行和关闭掉头检测的驾车快路径中检查目标节点与单行方向，未筛掉中间道路的方式禁行标志。参考文件的 `denied` 列出返回路线里同一 OSM ID 在包内均不允许该方式的道路，例如 bj03 的 685108435。Go 对所有路段执行方式限制，回放检查两个 404 和绕行结果，拒绝重用已知禁行 ID。
- Python 反向样本的主路顺序与 Go 相同，须逐段翻转坐标才能匹配摘要。Go 保证按行进方向连续，并包含实际查询点。Python 的虚拟段从投影点开始或结束。
- 匹配从 100 米逐次翻倍至 1600 米。Go 用道路包围盒网格和整条折线投影，Python 用邻近折线点及相邻段。Go 按秒运行多源 Dijkstra，在有可达备选终点时限制继续搜索的范围。Python 使用启发式搜索。长直线、等价路径、反向搜索与候选选择仍可能有差异。台阶、坡道和电梯楼层状态有合成测试，未在复杂室内场景做全面对照。提取包缺少 OSM 禁转关系，服务未实现关系禁转、分时管制或实时路况。

随后将 12 条请求按原顺序重复三遍，分别以 1 和 4 个客户端分批发送，全部 72 个响应与各自的首次 Go 响应逐字节一致。每组含 30 次成功路线及 6 次预期 404。计时从本机 HTTP 调用到读完响应，分位数采用最近秩，组总时间还包含校验和 CSV 记录。

| 同批客户端 | 请求数 | 总墙钟 ms | p50 ms | p95 ms |
|---:|---:|---:|---:|---:|
| 1 | 36 | 63.909 | 0.404 | 6.247 |
| 4 | 36 | 96.086 | 1.566 | 64.063 |

服务和回放客户端共享半核，限速等待计入墙钟时间。样本量小、路线较短且已预热，数据只描述此次回放，不能推算生产吞吐量或 Python 加速比。
