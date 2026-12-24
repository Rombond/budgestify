#!/usr/bin/env python3
"""A Budgestify server with invented data, to look at the app in the simulator.

    python3 ios/Tools/demo/demo.py            # http://127.0.0.1:8090, camille / demo-password (and alex; sam has nothing yet)
    python3 ios/Tools/demo/demo.py --empty    # no User yet: the first launch of a server

Builds the server, fills a temporary database through the API, and stops with Ctrl-C. Nothing is kept.
"""
import datetime as dt, json, os, signal, subprocess, sys, tempfile, time, urllib.error, urllib.request

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "../../.."))
ADDRESS = "127.0.0.1:8090"
TODAY = dt.date.today()
PASSWORD = "demo-password"


def day(offset):
    return (TODAY + dt.timedelta(days=offset)).isoformat()


def month_day(number, months=0):
    """A day of a month from this one, clamped to its length."""
    m = TODAY.year * 12 + TODAY.month - 1 + months
    for d in range(number, 27, -1):
        try:
            return dt.date(m // 12, m % 12 + 1, d).isoformat()
        except ValueError:
            pass
    return dt.date(m // 12, m % 12 + 1, min(number, 27)).isoformat()


def cad(amount):
    return {"minor": str(round(amount * 100)), "currency": "CAD"}


class Api:
    def __init__(self, token=None):
        self.token = token

    def __call__(self, method, path, body=None):
        request = urllib.request.Request(f"http://{ADDRESS}/api/v1{path}", method=method)
        if self.token:
            request.add_header("Authorization", f"Bearer {self.token}")
        if body is not None:
            request.add_header("Content-Type", "application/json")
            request.data = json.dumps(body).encode()
        try:
            with urllib.request.urlopen(request) as answer:
                text = answer.read()
                return json.loads(text) if text else None
        except urllib.error.HTTPError as error:
            sys.exit(f"{method} {path}: {error.code} {error.read().decode()}")


def register(login, name, invitation=None):
    body = {"login": login, "displayName": name, "password": PASSWORD, "locale": "fr", "deviceName": "Demo"}
    if invitation:
        body["invitation"] = invitation
    session = Api()("POST", "/auth/app/register", body)
    return Api(session["token"]), session["user"]["id"]


def flat(categories, out=None):
    out = {} if out is None else out
    for c in categories:
        if c.get("key"):
            out[c["key"]] = c["id"]
        flat(c["children"], out)
    return out


def upcoming(d):
    """The next time this day of the month comes: nothing of the demo is late."""
    return month_day(d) if month_day(d) >= str(TODAY) else month_day(d, 1)


def fill():
    camille, camille_id = register("camille", "Camille")
    alex, alex_id = register("alex", "Alex", camille("POST", "/invitations", {})["token"])
    register("sam", "Sam", camille("POST", "/invitations", {})["token"])
    home = camille("POST", "/households", {"name": "Maison", "referenceCurrency": "CAD", "timezone": "America/Toronto"})["id"]
    camille("POST", f"/households/{home}/invitations", {"login": "alex"})
    alex("POST", f"/me/household-invitations/{alex('GET', '/me/household-invitations')[0]['id']}/accept")
    camille("PUT", "/me", {"displayName": "Camille", "locale": "fr", "currency": "CAD", "timezone": "America/Toronto"})

    def account(api, name, kind, opening, **more):
        return api("POST", "/accounts", {"name": name, "type": kind, "currency": "CAD", "openingBalance": cad(opening), **more})["id"]

    main = account(camille, "Compte courant", "checking", 4120.50)
    joint = account(camille, "Compte joint", "checking", 2069.40, householdId=home)
    visa = account(camille, "Carte Visa", "credit_card", -310)
    tfsa = account(camille, "CELI", "investment", 0, investmentSubtype="tfsa")
    rrsp = account(camille, "REER", "investment", 0, investmentSubtype="rrsp")
    alex_account = account(alex, "Compte d’Alex", "checking", 1500)

    house = flat(camille("GET", f"/categories?householdId={home}"))
    mine = flat(camille("GET", "/categories"))

    def line(api, where, when, amount, what, category=None, **more):
        body = {"accountId": where, "date": when, "amount": cad(amount), "description": what, **more}
        if category:
            body["categoryId"] = category
        return api("POST", "/transactions", body)["id"]

    line(camille, visa, day(-1), -58, "Café du Coin", mine["restaurants"])
    line(camille, joint, day(-2), -129.20, "Épicerie du Marché", house["groceries"])
    line(camille, visa, day(-3), -38, "Salle de sport", mine["leisure"])
    line(camille, visa, day(-4), -27.80, "Atelier 4417")
    line(camille, visa, day(-4), -48.80, "Ramen Kōji", mine["restaurants"])
    line(camille, visa, day(-5), -110, "Librairie Page Blanche", mine["shopping"], tags=["cadeaux"])
    line(camille, visa, day(-6), -64.30, "Transport Express", mine["transport"])
    line(camille, visa, day(-7), -31.75, "Pharmacie du Parc", mine["health"])
    line(camille, visa, day(-8), -14.50, "SQ *KIOSQUE 88")
    line(camille, visa, day(-9), -22.10, "PAIEMENT 00231")
    line(camille, main, day(-12), 1985, "Salaire", mine["salary"])
    line(camille, main, day(-20), -4.95, "Frais de compte", mine["bank_fees"])
    line(camille, joint, day(-13), -65, "Internet", house["internet_phone"])
    line(alex, alex_account, day(-10), -578.40, "Réparation du toit", house["housing"], householdId=home, shared=True)
    for back in range(1, 7):
        line(camille, visa, month_day(18, -back), -[95, 118, 80, 120, 108, 112][back - 1], "Librairie Page Blanche", mine["shopping"])
        line(camille, joint, month_day(12, -back), -118.35 - 7 * back, "Épicerie du Marché", house["groceries"])
        for d in (5, 19):
            line(camille, main, month_day(d, -back), 1985, "Salaire", mine["salary"])
        line(camille, visa, month_day(20, -back), -38, "Salle de sport", mine["leisure"])
        line(camille, visa, month_day(8, -back), -16.99, "Vidéo en continu", mine["subscriptions"])
        line(camille, visa, month_day(3, -back), -11.99, "Musique en ligne")
    camille("POST", "/transfers", {"fromAccountId": main, "toAccountId": joint, "amount": cad(1000), "date": day(-21)})

    def charge(name, amount, unit="month", every=1, start=None, **more):
        schedule = {"every": every, "unit": unit, "start": start}
        return camille("POST", "/recurring-charges", {"name": name, "amount": cad(amount), "schedule": schedule, **more})["id"]

    charge("Loyer", -1450, start=upcoming(1), householdId=home, shared=True, accountId=joint, categoryId=house["rent"])
    charge("Électricité", -96, start=upcoming(15), householdId=home, shared=True, accountId=joint, categoryId=house["utilities"], amountVaries=True)
    charge("Internet", -65, start=upcoming(10), householdId=home, shared=True, accountId=joint, categoryId=house["internet_phone"])
    charge("Forfait mobile", -45, start=upcoming(12), accountId=visa, categoryId=mine["internet_phone"])
    charge("Salle de sport", -38, start=upcoming(20), accountId=visa, categoryId=mine["leisure"])
    charge("Vidéo en continu", -16.99, start=upcoming(8), accountId=visa, categoryId=mine["subscriptions"])
    charge("Assurance habitation", -420, unit="year", start=month_day(1, 2), accountId=main, categoryId=mine["insurance"], setAside=True)
    charge("Salaire", 1985, unit="week", every=2, start=day(2), accountId=main, categoryId=mine["salary"])

    for key, cap in {"shopping": 120, "food": 420, "leisure": 90, "health": 60, "transport": 130}.items():
        camille("PUT", f"/budget/caps/{mine[key]}", {"amount": cad(cap)})
    camille("PUT", f"/budget/caps/{house['food']}", {"amount": cad(600)})

    def security(symbol, name, kind="etf"):
        return camille("POST", "/securities", {"symbol": symbol, "name": name, "currency": "CAD", "kind": kind})["id"]

    world, bonds = security("MONDE.TO", "Actions du monde"), security("OBLIG.TO", "Obligations du Canada")
    for where, paid, buys in ((tfsa, 11200, ((world, "180", "42.10"), (bonds, "150", "22.40"))), (rrsp, 8000, ((world, "150", "40.75"),))):
        camille("POST", f"/accounts/{where}/operations", {"kind": "contribution", "date": day(-150), "amount": cad(paid)})
        for what, quantity, price in buys:
            camille("POST", f"/accounts/{where}/operations", {"kind": "buy", "date": day(-149), "securityId": what, "quantity": quantity, "price": price})
    year = TODAY.year
    for kind, limit in (("tfsa", 14000), ("rrsp", 9500)):
        camille("PUT", f"/contribution-room/{kind}/{year}", {"limit": cad(limit)})

    trip = camille("POST", "/households", {"name": "Chalet en mars", "referenceCurrency": "CAD", "kind": "trip", "timezone": "America/Toronto"})["id"]
    sam = camille("POST", f"/households/{trip}/guests", {"name": "Sam"})["id"]
    lodging = flat(camille("GET", f"/categories?householdId={trip}"))
    line(camille, visa, day(-15), -640, "Location du chalet", lodging.get("travel"), householdId=trip, shared=True)
    print(f"Demo data ready. Camille {camille_id}, Alex {alex_id}, guest {sam}")


def main():
    # asked to stop: the server stops too, and the temporary folder goes
    signal.signal(signal.SIGTERM, lambda *_: sys.exit())
    signal.signal(signal.SIGINT, lambda *_: sys.exit())
    with tempfile.TemporaryDirectory() as folder:
        binary = os.path.join(folder, "budgestify")
        subprocess.run(["go", "build", "-o", binary, "./cmd/budgestify"], cwd=os.path.join(ROOT, "backend"), check=True)
        # nothing from the developer's own .env
        env = {k: v for k, v in os.environ.items() if not k.startswith("BUDGESTIFY_") and not k.startswith("PLAID_")}
        env |= {"BUDGESTIFY_ADDR": ADDRESS, "BUDGESTIFY_DATABASE_URL": f"sqlite:{folder}/demo.db", "BUDGESTIFY_CONNECTOR": "fake",
                "BUDGESTIFY_PRICES": "fake", "BUDGESTIFY_FX_FETCH": "off", "BUDGESTIFY_ENV_FILE": f"{folder}/none",
                "BUDGESTIFY_TIMEZONE": "America/Toronto"}
        with open(os.path.join(folder, "server.log"), "w") as log:
            server = subprocess.Popen([binary], cwd=folder, env=env, stdout=log, stderr=log)
            try:
                for _ in range(100):
                    try:
                        urllib.request.urlopen(f"http://{ADDRESS}/api/v1/health")
                        break
                    except OSError:
                        if server.poll() is not None:
                            sys.exit(open(log.name).read())
                        time.sleep(0.1)
                if "--empty" not in sys.argv:
                    fill()
                print(f"http://{ADDRESS}  camille / {PASSWORD}", flush=True)
                server.wait()
            finally:
                server.terminate()
                server.wait()


main()
