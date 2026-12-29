# go-osr

[系统设计讲义 · 路网路径搜索](https://dontreadthisline.github.io/go-osr/)　·　[讲义源码](docs-book/)

用 Go 直接读取 [py-osr](https://github.com/dontreadthisline/py-osr) 的路网提取包，提供按时间成本规划的独立 HTTP 服务，以及按路网距离规划骑行和驾车路线的库。包名为 `wayrouter`，只用 Go 标准库。Python 提取器和原有路由服务可继续独立使用。

## 独立 HTTP 服务

每段路线的 `properties.nav` 给出进出方向和路口可选分支。识别环岛、匝道和路牌还需加载[导航属性文件](NAVIGATION.md)。

将 `OSR_DATA` 设为完整的 py-osr 提取目录，在本模块运行 `go run ./cmd/go-osr`。默认监听 `localhost:8401`，可用 `-listen` 和 `-data` 指定地址和数据目录。进程只读路网，用 Go 在本地完成匹配、搜索与 GeoJSON 输出。现有 Python 服务和前端代理配置可以保持原样。

```sh
curl -fsS http://localhost:8401/api/health
curl -fsS http://localhost:8401/api/route -H 'Content-Type: application/json' -d '{
  "start":{"lat":40.066612,"lng":116.412684},
  "destination":{"lat":40.0675,"lng":116.4175},
  "profile":"car","direction":"forward","routing":"dijkstra","max":86400,"uturn":false
}'
```

示例在实测路网上返回 541 米、34 秒、6 段折线，首条有名道路为太平庄中街。步行、轮椅、骑行和驾车共用一个进程。详见[接口、限制、Python 差异及半核实测](benchmark/api/README.md)。

## 距离路由库

**选型建议**　先用 A* 做精确查询。北京长距离组中，A* 骑行和驾车的墙钟 p50 分别为 0.537 和 0.465 ms。若重复查询集中在固定区域，可试 ALT。四个地标使该组平均展开数下降约 35% 和 36%，骑行 p50 仍略高于 A*。需要缩短中位延时且能接受绕行时可试加权 A*。本次最大绕行为 61.58 m（2.513%），理论上界为 25%。[分组结果与限制](benchmark/README.md) · [原始样本](benchmark/results/)

[三城扩展实验](benchmark/cities/README.md)另取北京、上海、深圳 96 对端点，覆盖 0.5 至 12 公里。普通 A* 的 p95 优于本次地标配置，ALT 的中位数更低。19 次触及 Dijkstra 搜索上限的查询单独复查，另有 12 次匹配失败。两批数据分别报告。

### 库的输入和范围

- 使用 Linux 小端 64 位环境、Go 1.22 或以上。准备 py-osr 的完整提取目录，包含 `manifest.json` 和 C 序 NPY v1 数组。可在 py-osr 项目中用 `uv run py-osr extract -i region.osm.pbf -o graph --shards 1` 生成自己的数据。真实回归与基准依赖覆盖北京的相同版本路网，身份信息见[预处理记录](benchmark/results/bike-preprocess.csv)。仓库不含路网原始数据。
- `Open` 每个方式在进程启动时调用一次。它只读映射数组，并按可通行 way 的包围盒建立 0.05° 网格。映射随进程存活。请使用可信且索引一致的提取包，运行期间保持文件不变。加载器检查格式、数组长度和末端偏移，未逐项审计全部内部索引。
- 输入为 WGS84 经度、纬度，分别在 250 m 内匹配最近的一条可用折线。只搜索这对匹配点之间的路线，匹配不通时不会轮换其他候选。沿折线对相邻点的大圆距离求和，单位为米，两端接入距离不计入。多候选匹配、按时间计价、楼层和步行由 HTTP 服务提供。
- 按 `bike` 或 `car` 读取 way 与节点通行标志、方式专用单行标志及反向单行标志。禁止在同一 way 的同一位置立即折返，允许沿闭环回到同一路口。零长度自环不能重置来路。
- **本次提取包没有 OSM 禁转关系**。可在 `Open` 传入 `[]wayrouter.Turn{{From: 12, Via: 34, To: 56}}` 这样的定向禁转，三个编号依次是包内来路、路口和去路的索引，示例数字仅说明格式。入口检查两条路是否经过该节点。规则限制换路，同一位置直行不受影响。未实现 via-way、时段限制或自动解析 OSM 关系。基准传入 nil，禁转由合成图验证。

### 调用距离路由库

在本模块下的子包中导入 `"wayrouter"`。以下示例在启动时打开提取目录，查询时复用同一实例。需要原始 way ID 与行进方向的折线时，对每个 `route.Legs` 元素调用 `router.Shape(leg)`。

```go
package example

import "wayrouter"

func openBike(dir string) (*wayrouter.Router, error) {
    return wayrouter.Open(dir, "bike", nil)
}

func ride(router *wayrouter.Router) (wayrouter.Route, error) {
    from := wayrouter.Point{116.412684, 40.066612}
    to := wayrouter.Point{116.424167, 40.070428}
    return router.SearchLimit(from, to, wayrouter.AStar, 150000)
}
```

`Search` 无展开上限。`SearchLimit` 的正数上限统计两侧实际展开的有效状态，跳过旧队列项。超限返回 `ErrLimit`，不能据此判为不可达。用 `errors.Is` 区分坐标越界或非有限值 `ErrCoordinate`、无法匹配 `ErrSnap`、未知算法 `ErrAlgorithm`、无地标索引 `ErrLandmarks`、不可达 `ErrUnreachable` 和路径校验失败 `ErrPath`。仅在无错误时使用路线。

## 五种搜索

| 常量 | 搜索方式 | 距离保证 |
|---|---|---|
| `Dijkstra` | 按累计米数展开，用作真实路网基线 | 最短 |
| `AStar` | 以当前点到终点的大圆距离作下界 | 最短 |
| `Bidirectional` | 双向 Dijkstra，在兼容的路口状态会合。当两侧队首成本之和不小于已知最佳路线时停止 | 最短 |
| `ALT` | 预处理地标距离，用三角不等式提高 A* 下界 | 最短 |
| `Weighted` | 按已走距离加 1.25 倍大圆下界排序，允许更低成本重开状态 | 至多最短距离的 1.25 倍 |

[搜索实现](internal/routing/search.go)用 way 索引、该路口在折线上的位置及行进方向区分状态。这样能辨认同一条路上的多个入口，也能中途换路再回到原路。反向搜索仍按正向行车次序判断单行和禁转。展开时沿折线走到下一路口或匹配点。回溯把两侧路径接成正向路段序列。[路径校验](internal/routing/router.go)重新检查连接、方向、通行、禁转、中间路口、端点和逐段长度。`Leg.From` 和 `Leg.To` 是带小数的全局折线点下标。

[ALT](internal/routing/landmark.go) 先调用 `indexed, err := router.WithLandmarks(seeds, 6000)`，检查错误后用 `indexed.Search(from, to, wayrouter.ALT)`。每个种子选取匹配路段沿路更近的可达路口，重复地标去重。在去掉单行和禁转约束的无向图上，以每个地标为源运行有半径上限的 Dijkstra。表外距离取上限，路段内终点通过相邻路口补上部分路段距离。取各地标到当前点和终点的距离差绝对值，再与大圆距离取最大值。截断不会扩大距离差，放宽通行约束也不会增加最短距离，所以下界仍有效。

加权搜索使用可采纳的大圆下界。最短路径上待展开的下一状态，其前缀成本加 1.25 倍剩余下界最多为最优值的 1.25 倍。更优前缀可重新入队，只有已有路线不长于队首估计时才结束或剪枝。该保证限定在相同匹配点、通行模型和成功返回的查询内。

## 开发与验证

距离库与 HTTP 服务共用路网读取和几何计算，采用不同的目标函数。修改代价模型时，先区分调用入口。库的 `SearchLimit` 以米比较路径，`limit` 限制展开的状态数。HTTP 的 `max` 限制含偏好罚时的成本，`-expansions` 另行限制状态数。两条路线即使端点相同，匹配候选和通行方式也可能不同。

| 修改内容 | 代码入口 | 验证重点 |
|---|---|---|
| 距离库与 HTTP 构造函数 | [router.go](router.go)、[api.go](api.go) | 调用方继续导入 `wayrouter`，保留算法常量、错误值与方法签名 |
| 命令参数和进程生命周期 | [cmd/go-osr](cmd/go-osr/main.go)、[config](config/app.go)、[bootstrap](bootstrap/app.go) | `-data` 优先于 `OSR_DATA`。命令处理信号，启动层装配处理器并在停机时等待在途请求 |
| HTTP 接口 | [routes](routes/web.go)、[控制器](app/http/controllers/routing.go) | 路径和方法精确匹配，控制器校验 JSON，并将查询错误映射为 HTTP 状态码 |
| 请求策略 | [应用服务](app/services/routing.go) | 方向、步行速度、超时和展开上限。路线与矩形查询共用并发名额，响应编码后释放，健康检查独立 |
| 路网格式 | [internal/network](internal/network/) | 检查列类型与长度、路口邻接、网格覆盖和导航摘要。多方式查询共享只读几何与网格 |
| 查询算法 | [internal/routing](internal/routing/) | [距离搜索](internal/routing/search.go)、[时间成本搜索](internal/routing/travel.go)、[楼层转换](internal/routing/levels.go)、[矩形查询](internal/routing/bbox.go) 均可脱离 HTTP 验证 |

[justfile](justfile) 提供串行开发命令。`just build` 编译全部包，`just check` 顺序运行测试与 vet。未设置数据变量时，[小型提取包](internal/testnet/extract.go)在测试目录生成三条道路、四个路口和一个折线中间点，覆盖[距离库调用](router_test.go)、[通行限制与请求校验](api_test.go)和[导航属性](navigation_test.go)。更改列格式时同步更新该数据及[加载错误测试](internal/network/extract_test.go)。

使用北京样本时，设置 `OSR_DATA` 后运行 `just check` 可验证两种方式与五种算法。另设 `OSR_NAV` 可运行环岛与匝道测试。启动服务仍须显式传入 `-nav`。在两个终端分别执行以下命令。

```sh
# 终端一，未准备导航属性时省略 -nav 及其参数
just serve -nav "$OSR_NAV"
```

```sh
# 终端二，按服务的实际监听端口回放
just replay 8401
```

回放先核对 30 个[对照请求](benchmark/api/python.jsonl)，再对 12 个请求各重复三轮，分别使用 1 和 4 个客户端。重复响应应与同一服务的首次响应逐字节一致。比较[历史结果](benchmark/api/results.csv)时按用例和客户端数分组，保留重复次数，忽略并发返回顺序和 `wall_us`。四项已知的 Python 差异见[接口实测](benchmark/api/README.md#实测结果)。

## 复现

从模块根目录运行。先把 `OSR_DATA` 设为已有提取目录的绝对路径。以下命令限制为单进程串行构建、测试。实测另由外层 cgroup 限制为每 100 ms 使用 50 ms CPU，单设 `GOMAXPROCS=1` 不会产生半核配额。

```sh
export GOMAXPROCS=1
go test -p 1 -parallel 1 -count=1 -v ./...
go vet -p 1 ./...
```

无提取包时可取消设置 `OSR_DATA`，仍能运行 [Bellman–Ford 对照](internal/routing/oracle_test.go)、[地标下界测试](internal/routing/landmark_test.go) 和 [CSV 复算](results_test.go)。真实回归 `TestReal` 需要北京样本。正式基准在独立进程中按方式和批次执行。每个输出文件仅允许新建，避免覆盖既有实测。

```sh
set -e
: "${OSR_DATA:?请设置北京路网提取目录}"
export OSR_DATA GOMAXPROCS=1
export OSR_OUT="$(mktemp -d)"
unset OSR_PROBE
for alt in 0 1; do
  for mode in bike car; do
    OSR_ALT="$alt" OSR_BENCH_MODE="$mode" go test -p 1 -count=1 -run '^TestMeasure$' -v
  done
done
OSR_RESULTS="$OSR_OUT" go test -p 1 -count=1 -run '^TestResults$' -v
printf '%s\n' "$OSR_OUT"
```

只检查规模时可设置 `OSR_PROBE=1` 运行单次 `TestMeasure`，它只做预处理和 Dijkstra 探测。比较不同提取包时请重新核对路线和预期结果。

## 构建讲义

在仓库根目录运行 `./scripts/build-docs.sh`，需要 Quarto（工作流使用 1.11.10）和 Python 3.9 或更高版本。脚本校验封面、概述、十一章、搜索目标、插图与本地 KaTeX 资源。静态站点输出到 `docs-book/book/`。推送到 main 后由 [Pages 工作流](.github/workflows/pages.yml)构建和部署，发布产物仅含静态书。
