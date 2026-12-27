"""Join a sorted OSR v1 way column against the same OSM PBF by OSM ID."""
import argparse
from hashlib import sha256
import json
from pathlib import Path

import numpy as np
import osmium


def extract(pbf, extract_dir, out):
    ids = np.load(extract_dir / 'way_osm_id.npy', mmap_mode='r')
    if ids.dtype != '<i8' or ids.ndim != 1:
        raise ValueError('expected little endian int64 way IDs')
    if (ids[1:] < ids[:-1]).any():
        raise ValueError('expected sorted OSR way IDs')
    out.mkdir(exist_ok=True, parents=True)
    nav = np.zeros(len(ids), dtype='<u4')
    keys = {('', '', '', '', '', False): 0}
    i = 0
    expected = int(ids[0])
    for way in osmium.FileProcessor(str(pbf), osmium.osm.WAY):
        wid = way.id
        if wid < expected:
            continue
        if wid != expected:
            raise ValueError(f'OSM way {expected} missing. Check that both snapshots match.')
        tags = way.tags
        h = tags.get('highway', '')
        ref = tags.get('ref', '')
        dest = tags.get('destination', '') or tags.get('destination:ref', '')
        fwd = tags.get('destination:forward', '') if 'destination:forward' in tags else ''
        back = tags.get('destination:backward', '') if 'destination:backward' in tags else ''
        ring = tags.get('junction') in ('roundabout', 'circular')
        key = (h, ref, dest, fwd, back, ring)
        code = keys.setdefault(key, len(keys))
        while i < len(ids) and ids[i] == wid:
            nav[i] = code
            i += 1
        if i % 1000000 == 0:
            print(f'{i} / {len(ids)} ways, {len(keys)} combinations', flush=True)
        if i == len(ids):
            break
        expected = int(ids[i])
    if i != len(ids):
        raise ValueError('PBF ended before last way')
    rows = [dict(highway=h, ref=r, destination=d, forward=f, backward=b, roundabout=o)
            for h, r, d, f, b, o in keys]
    np.save(out / 'nav_code.npy', nav)
    (out / 'nav.json').write_text(json.dumps({
        'version': 1, 'way_sha256': sha256(ids).hexdigest(),
        'code_sha256': sha256(nav).hexdigest(), 'rows': rows,
    }, ensure_ascii=False, separators=(',', ':')), encoding='utf-8')
    print(f'{i} ways, {len(keys)} combinations, {sum(row["roundabout"] for row in rows)} roundabout groups')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('pbf', type=Path)
    parser.add_argument('extract_dir', type=Path)
    parser.add_argument('output', type=Path)
    args = parser.parse_args()
    extract(args.pbf, args.extract_dir, args.output)
