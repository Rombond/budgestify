"""Downloads the names and categories of Overture Maps places (about 1 GB kept): python fetch.py DIR [RELEASE]"""
import sys
from multiprocessing import Pool

import duckdb

DIR, RELEASE = sys.argv[1], (sys.argv[2:] or ["2026-12-16.0"])[0]
PLACES = f"s3://overturemaps-us-west-2/release/{RELEASE}/theme=places/type=place/*"


def connect():
    c = duckdb.connect()
    c.execute("install httpfs; load httpfs; set s3_region='us-west-2'; set threads=5; set memory_limit='4GB'")
    return c


def one(job):
    i, url = job
    connect().execute(f"""copy (select lower(names.primary) name, addresses[1].country cc, basic_category b, taxonomy.primary t,
        count(*) n from read_parquet('{url}') where confidence > 0.4 and basic_category is not null and names.primary is not null
        group by all having n > 1 or hash(name) % 3 = 0) to '{DIR}/p{i:02d}.parquet' (compression zstd)""")


if __name__ == "__main__":
    files = sorted(r[0] for r in connect().execute(f"select file from glob('{PLACES}')").fetchall())
    with Pool(4) as pool:
        pool.map(one, enumerate(files))
