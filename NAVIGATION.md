# 从路线读取路口信息

北京建国门附近的一条驾车路线经过路网节点 219721。车辆沿环岛向西行驶，正北方还有一个出口通往建国门北大街。路线折线只记录了向西的那条边。要数清车辆驶出环岛前经过几个出口，还得知道这里能向北开。

`POST /api/route` 在每段 GeoJSON 的 `properties.nav` 中返回路段及其起点的其他可行方向。下面是该路口的实测结果。

```json
{
  "profile":"car", "node":219721,
  "way_id":114917286, "name":"", "highway":"tertiary",
  "ref":"", "destination":"", "roundabout":true,
  "heading":270, "end_heading":270,
  "alternatives":[{
    "way_id":173221624, "name":"建国门北大街", "highway":"tertiary",
    "ref":"", "destination":"", "roundabout":false, "heading":0
  }]
}
```

- `node` 只在当前提取包内有效。首段从输入坐标出发，取 -1。首尾两段的旧字段 `osm_way_id` 仍为 0，`nav.way_id` 给出实际行驶的 OSM way。纯接驳、8 米以内直接连线等没有对应道路的情况取 0。
- 北为 0°，顺时针递增。进路口看上一段的 `end_heading`，出路口看本段的 `heading`。从端点向内找首个相距至少 12 米的形点，短段取能找到的最远端点。首尾段计算时去掉输入坐标到道路的接驳线。
- `alternatives` 从该节点的相邻边中排除已选方向和来路，按当前出行方式检查单行方向、通行权限、下游节点和楼层。按折线位置及方向识别分支，同一 way 可出现多次。只包含图上能到达相邻节点的分支。当前提取包未处理 OSM 转向限制关系，无法据此判断所有禁转情形。
- `name` 来自路网提取包。加载导航属性后，`highway` 和 `ref` 来自 OSM 同名标签，`roundabout` 标记 junction 为 roundabout 或 circular 的路段。路牌按行驶方向优先取 destination:forward 或 destination:backward，再取 destination、destination:ref。缺失的字符串留空。未加载属性时环岛字段固定为 false。

## 生成和验证

在 go-osr 仓库中运行。Python 环境需要 numpy 和 osmium。PBF 按 way ID 升序排列，与提取包来自同一快照。更新路网时同步重新生成文件。

```sh
export OSR_DATA=../../data/osr-extract
export OSR_NAV=../../data/osr-nav
OPENBLAS_NUM_THREADS=1 OSMIUM_POOL_THREADS=1 ../py-osr/.venv/bin/python tools/extract_nav.py \
  ../../data/china-latest.osm.pbf "$OSR_DATA" "$OSR_NAV"
go test -run TestBeijingNavigation -v
go run ./cmd/go-osr -nav "$OSR_NAV"
```

脚本以 way ID 归并两份数据，将重复的标签组合存入 `nav.json`。每条道路在 `nav_code.npy` 占 4 字节。本次中国路网的 8,663,953 条记录共用 23,743 组属性，两份文件合计约 36 MiB。服务启动时核对路网 ID 列及属性编号列的 SHA-256。相同 ID 的标签变化无法通过此校验发现。

`TestBeijingNavigation` 在本地快照上验证两条驾车路线。坐标顺序为经度、纬度。

| 路口 | 起点 | 终点 | 预期 |
|---|---|---|---|
| 建国门 | 116.4311142, 39.9085842 | 116.4282858, 39.9057558 | 经过环岛 |
| 朝阳门 | 116.4277900, 39.9309400 | 116.4297900, 39.9289400 | 经过 trunk_link 匝道 |
