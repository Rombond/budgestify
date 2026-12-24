#!/usr/bin/env python3
"""Fills an empty local Budgestify server with invented data, to look at the app: two Users, a Household, a trip.

    tools/seed.py http://127.0.0.1:8095

Sign in with camille or alex, password "budgestify". Refuses any address that is not this computer.
"""
import datetime, http.cookiejar, json, random, sys, urllib.parse, urllib.request

SERVER = sys.argv[1].rstrip("/")
if urllib.parse.urlparse(SERVER).hostname not in ("127.0.0.1", "localhost"):
    sys.exit("only a server on this computer: never fill a real budget")
TODAY = datetime.date.today()
random.seed(7)


class User:
    def __init__(self, login, name, invitation=None):
        self.http = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        body = {"login": login, "displayName": name, "password": "budgestify", "locale": "fr"}
        if invitation:
            body["invitation"] = invitation
        self.call("POST", "/auth/register", body)
        self.id = self.call("GET", "/me")["id"]

    def call(self, method, path, body=None):
        request = urllib.request.Request(SERVER + "/api/v1" + path, method=method, data=None if body is None else json.dumps(body).encode(), headers={"Content-Type": "application/json"})
        try:
            answer = self.http.open(request).read()
        except urllib.error.HTTPError as error:
            sys.exit(f"{method} {path} {body}: {error.code} {error.read().decode()}")
        return json.loads(answer) if answer else None

    def post(self, path, **body):
        return self.call("POST", path, body)


def cad(amount):
    return {"minor": str(round(amount * 100)), "currency": "CAD"}


def ago(days):
    return str(TODAY - datetime.timedelta(days=days))


def day(number, months=0):
    month = TODAY.year * 12 + TODAY.month - 1 + months
    return str(datetime.date(month // 12, month % 12 + 1, number))


camille = User("camille", "Camille")
alex = User("alex", "Alex", camille.post("/invitations")["token"])

home = camille.post("/households", name="Maison", referenceCurrency="CAD", timezone="America/Toronto")["id"]
trip = camille.post("/households", name="Lisbonne", referenceCurrency="CAD", kind="trip")["id"]
for household in (home, trip):
    camille.post(f"/households/{household}/invitations", login="alex")
for invitation in alex.call("GET", "/me/household-invitations"):
    alex.post(f"/me/household-invitations/{invitation['id']}/accept")


def account(user, name, kind, balance, **more):
    return user.post("/accounts", name=name, type=kind, currency="CAD", openingBalance=cad(balance), **more)["id"]


checking = account(camille, "Compte courant", "checking", 2400)
card = account(camille, "Carte Visa", "credit_card", -310)
savings = account(camille, "Épargne", "savings", 8200)
tfsa = account(camille, "CELI", "investment", 0, investmentSubtype="tfsa")
joint = account(camille, "Compte commun", "checking", 1900, householdId=home)
alex_card = account(alex, "Carte Alex", "credit_card", -120)


def named(tree):
    return {name: id for c in tree for name, id in {**named(c.get("children") or []), c["name"]: c["id"]}.items()}


own, shared = named(camille.call("GET", "/categories")), named(camille.call("GET", f"/categories?householdId={home}"))


GROCERIES, RESTAURANTS, INCOME, INTERNET = "Courses", "Restaurants", "Salaire", "Internet et téléphone"
HOUSING, INSURANCE, TRANSPORT, LEISURE = "Loyer", "Assurances", "Transports en commun", "Loisirs"


def line(user, on, amount, when, description, category=None, names=own, **more):
    if when > str(TODAY):
        return None
    if category:
        more["categoryId"] = names[category]
    return user.post("/transactions", accountId=on, amount=cad(amount), date=when, description=description, **more)["id"]


for months in range(-6, 1):
    line(camille, checking, 2310, day(1, months), "Paie Atelier Nord", INCOME)
    line(camille, checking, 2310, day(15, months), "Paie Atelier Nord", INCOME)
    line(camille, joint, -1450, day(1, months), "Loyer", HOUSING, shared, householdId=home, shared=True)
    line(camille, card, -96.40, day(5, months), "Passe de transport", TRANSPORT)
for days in range(0, 150):
    if days % 4 == 1:
        who, on = (camille, card) if days % 8 == 1 else (alex, alex_card)
        line(who, on, -random.randint(3200, 14800) / 100, ago(days), "Marché du Quartier", GROCERIES, shared, householdId=home, shared=True)
    if days % 3 == 0:
        line(camille, card, -random.randint(380, 1900) / 100, ago(days), "Café du Coin", RESTAURANTS, own)
    if days % 9 == 2:
        line(camille, card, -random.randint(1500, 6000) / 100, ago(days), "Cinéma Lumière", LEISURE, own, tags=["sorties"])
for days, name in ((2, "Quincaillerie Boréale"), (6, "Quincaillerie Boréale"), (3, "Librairie des Quais"), (12, "Librairie des Quais"), (8, "Studio Souplesse"), (22, "Studio Souplesse")):
    line(camille, card, -random.randint(1200, 7000) / 100, ago(days), name)
for months in range(-6, 1):
    for on, amount in ((joint, 1500), (card, 850)):
        if day(3, months) <= str(TODAY):
            camille.post("/transfers", fromAccountId=checking, toAccountId=on, amount=cad(amount), date=day(3, months), description="Virement mensuel")
camille.post("/transfers", fromAccountId=checking, toAccountId=savings, amount=cad(400), date=ago(4), description="Virement vers l’épargne")
for days, amount, name in ((20, -184.20, "Tramway et musées"), (19, -96.80, "Restaurant du port")):
    line(camille, card, amount, ago(days), name, householdId=trip, shared=True)


def charge(name, amount, start, unit="month", every=1, category=None, names=own, on=checking, **more):
    camille.post("/recurring-charges", name=name, amount=cad(amount), schedule={"every": every, "unit": unit, "start": start}, accountId=on, categoryId=names[category], graceDays=5, **more)


soon = (TODAY + datetime.timedelta(days=2)).isoformat()
charge("Paie Atelier Nord", 2310, day(1, -6), category=INCOME)
charge("Loyer", -1450, day(1, -6), category=HOUSING, names=shared, on=joint, householdId=home, shared=True)
charge("Passe de transport", -96.40, day(5, -6), category=TRANSPORT, on=card)
charge("Internet", -65, soon, category=INTERNET)
charge("Assurance habitation", -540, (TODAY + datetime.timedelta(days=9)).isoformat(), unit="year", category=INSURANCE)

for names, category, amount in ((own, RESTAURANTS, 60), (own, LEISURE, 150), (own, TRANSPORT, 110), (shared, GROCERIES, 700), (shared, HOUSING, 1600)):
    camille.call("PUT", f"/budget/caps/{names[category]}", {"amount": cad(amount)})

for symbol, name, quantity, price in (("NORD", "Fonds Boréal Monde", "42", "31.20"), ("QUAI", "Obligations des Quais", "60", "18.75")):
    security = camille.post("/securities", symbol=symbol, name=name, currency="CAD", kind="etf")["id"]
    camille.post(f"/accounts/{tfsa}/operations", kind="contribution", date=ago(101), amount=cad(float(quantity) * float(price) + 5))
    camille.post(f"/accounts/{tfsa}/operations", kind="buy", date=ago(100), securityId=security, quantity=quantity, price=price, fees=cad(4.95))
camille.call("PUT", f"/contribution-room/tfsa/{TODAY.year}", {"limit": cad(7000)})
print("camille and alex, password budgestify")
