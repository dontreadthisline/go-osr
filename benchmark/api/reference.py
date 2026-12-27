"""Optional offline oracle. Run with py-osr's existing interpreter, never from Go."""
import csv
import hashlib
import json
import os
import struct
import sys
from pathlib import Path

import numpy as np
from fastapi.testclient import TestClient
from py_osr.api import create_app
from py_osr.graph import RoutingGraph
from py_osr.route import Router
from py_osr.spatial import PointIndex


def cases():
    yield "health", "health", None
    with Path(__file__).parents[1].joinpath("routes.csv").open() as f:
        for row in csv.DictReader(f):
            if row["id"] not in ("bj01", "bj03", "bj04", "bj08"):
                continue
            def location(prefix):
                return dict(lat=float(row[prefix + "_lat"]), lng=float(row[prefix + "_lon"]))
            for profile in ("foot", "bike", "car"):
                req = dict(start=location("from"), destination=location("to"),
                           profile=profile, direction="forward", max=86400, routing="dijkstra")
                if profile == "car":
                    req["uturn"] = False
                yield row["id"] + "-" + profile, "route", req
            if row["id"] == "bj01":
                pair = dict(start=location("from"), destination=location("to"))
                for name, extra in [
                    ("default", {}), ("speed", dict(footSpeed=2)),
                    ("wheelchair", dict(profile="wheelchair")),
                    ("uturn", dict(profile="car")), ("backward", dict(profile="bike", direction="backward")),
                    ("max", dict(max=1)), ("direct", dict(destination=pair["start"])),
                    ("bad-mode", dict(profile="plane")), ("bad-dir", dict(direction="up")),
                    ("bad-alg", dict(routing="astar")), ("bad-max", dict(max=100001)),
                    ("bad-speed", dict(footSpeed=0)), ("bad-pos", dict(start={"lat":91, "lng":0})),
                    ("outside", dict(start={"lat":0, "lng":0})),
                ]:
                    yield name, "route", pair | extra
    for endpoint in ("levels", "graph", "platforms"):
        yield endpoint, endpoint, dict(waypoints=[116.41, 40.065, 116.418, 40.068])


def summarize(graph, req, name, body):
    if "metadata" in body:
        roads = [f for f in body["features"] if f["properties"]["osm_way_id"]]
        ids = [f["properties"]["osm_way_id"] for f in roads]
        shape = hashlib.sha256()
        for f in roads:
            pts = f["geometry"]["coordinates"]
            shape.update(struct.pack("<I", len(pts)))
            for pt in pts:
                shape.update(struct.pack("<dd", *pt))
        result = dict(**body["metadata"], features=len(body["features"]),
                      ways=ids, shape=shape.hexdigest())
        if req.get("profile") in ("bike", "car") and ids:
            access = graph.way_bike if req["profile"] == "bike" else graph.way_car
            keys = np.array(sorted(set(ids)))
            ways = graph.way_osm_id
            pos = np.searchsorted(keys, ways).clip(max=len(keys) - 1)
            idx = np.flatnonzero(keys[pos] == ways)
            denied = set(graph.way_osm_id[idx[~access[idx]]].tolist())
            allowed = set(graph.way_osm_id[idx[access[idx]]].tolist())
            result["denied"] = sorted(denied - allowed)
        return result
    if name in ("graph", "platforms"):
        return dict(features=len(body["features"]))
    if isinstance(body, dict) and isinstance(body.get("detail"), list):
        return dict(detail="validation")
    return body


if __name__ == "__main__":
    graph = RoutingGraph.load(Path(os.environ["OSR_DATA"]))
    with TestClient(create_app(Router(graph, PointIndex.build(graph)))) as client:
        with open(sys.argv[1], "x", encoding="utf-8") as out:
            for name, endpoint, req in cases():
                url = "/api/" + endpoint
                res = client.get(url) if req is None else client.post(url, json=req)
                record = dict(case=name, path=url, request=req, status=res.status_code,
                              python=summarize(graph, req, name, res.json()))
                print(json.dumps(record, separators=(",", ":")), file=out, flush=True)
