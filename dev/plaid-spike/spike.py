#!/usr/bin/env python3
"""Throwaway Plaid Trial spike (M0). Not production code.

Run from repo root:  python3 -I dev/plaid-spike/spike.py
Open http://localhost:8765, connect one institution per click.
Each successful connection consumes 1 of the 10 lifetime Trial Items.
Dumps raw JSON to dev/plaid-spike/out/<institution>/ (gitignored): real bank data in clear, delete it after use.
The access token is never written to disk (ADR 0008): it is lost when the script ends, and with
it the use of that Item.
"""
import json, os, pathlib, urllib.request
from http.server import BaseHTTPRequestHandler, HTTPServer

ROOT = pathlib.Path(__file__).resolve().parent
OUT = ROOT / "out"
for line in (ROOT.parent.parent / ".env").read_text().splitlines():
    if "=" in line and not line.startswith("#"):
        k, v = line.split("=", 1)
        os.environ.setdefault(k.strip(), v.strip())
CID, SECRET = os.environ["PLAID_CLIENT_ID"], os.environ["PLAID_SECRET"]
BASE = "https://production.plaid.com"


def plaid(path, body):
    body = {"client_id": CID, "secret": SECRET, **body}
    req = urllib.request.Request(BASE + path, json.dumps(body).encode(),
                                 {"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            return json.load(r)
    except urllib.error.HTTPError as e:
        return json.load(e)


def save(inst, name, data):
    d = OUT / inst
    d.mkdir(parents=True, exist_ok=True)
    p = d / f"{name}.json"
    p.write_text(json.dumps(data, indent=2, ensure_ascii=False))
    p.chmod(0o600)


def dump(access_token, inst):
    save(inst, "accounts", plaid("/accounts/get", {"access_token": access_token}))
    cursor, added, pages = None, [], 0
    while pages < 50:
        b = {"access_token": access_token, "count": 500}
        if cursor:
            b["cursor"] = cursor
        r = plaid("/transactions/sync", b)
        if "error_code" in r:
            save(inst, "transactions_error", r)
            break
        added += r["added"]
        cursor, pages = r["next_cursor"], pages + 1
        if not r["has_more"]:
            break
    save(inst, "transactions", {"count": len(added), "cursor": cursor, "added": added})
    save(inst, "holdings", plaid("/investments/holdings/get", {"access_token": access_token}))
    save(inst, "investment_transactions", plaid("/investments/transactions/get", {
        "access_token": access_token, "start_date": "2024-11-01", "end_date": "2026-11-18"}))
    return len(added)


PAGE = """<!doctype html><meta charset=utf-8><title>Plaid spike</title>
<body style="font-family:sans-serif;max-width:600px;margin:40px auto">
<h1>Budgestify · Plaid spike</h1>
<p>Each successful connection uses 1 of the 10 lifetime Trial Items.</p>
<button id=go style="font-size:1.2em">Connect a bank</button>
<pre id=log></pre>
<script src="https://cdn.plaid.com/link/v2/stable/link-initialize.js"></script>
<script>
const log = t => document.getElementById('log').textContent += t + '\\n';
document.getElementById('go').onclick = async () => {
  const {link_token, error_message} = await (await fetch('/link_token', {method:'POST'})).json();
  if (!link_token) return log('link_token error: ' + error_message);
  Plaid.create({token: link_token,
    onSuccess: async (public_token, meta) => {
      log('Connected: ' + meta.institution.name + ', fetching data...');
      const r = await (await fetch('/exchange', {method:'POST',
        body: JSON.stringify({public_token, institution: meta.institution.name})})).json();
      log(JSON.stringify(r));
    },
    onExit: (err) => err && log('exit: ' + JSON.stringify(err)),
  }).open();
};
</script>"""


class H(BaseHTTPRequestHandler):
    def _json(self, obj):
        b = json.dumps(obj).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.end_headers()
        self.wfile.write(PAGE.encode())

    def do_POST(self):
        if self.path == "/link_token":
            return self._json(plaid("/link/token/create", {
                "client_name": "Budgestify", "language": "fr",
                "country_codes": ["CA", "US"], "user": {"client_user_id": "spike-1"},
                "products": ["transactions"], "optional_products": ["investments"],
                "transactions": {"days_requested": 730}}))
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        r = plaid("/item/public_token/exchange", {"public_token": body["public_token"]})
        if "access_token" not in r:
            return self._json(r)
        inst = "".join(c for c in body["institution"] if c.isalnum()) or "unknown"
        save(inst, "item", {"item_id": r["item_id"]})
        n = dump(r["access_token"], inst)
        self._json({"institution": inst, "transactions": n, "saved_to": str(OUT / inst)})

    def log_message(self, *a):
        pass


if __name__ == "__main__":
    print("Open http://localhost:8765")
    HTTPServer(("127.0.0.1", 8765), H).serve_forever()
