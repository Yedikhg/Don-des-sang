"""Independent HTTP smoke for a disposable Urgence-Sang demo, never production."""
import json
import secrets
import sys
import urllib.error
import urllib.parse
import urllib.request
import uuid

base = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8080").rstrip("/")
parsed = urllib.parse.urlsplit(base)
if parsed.scheme != "http" or parsed.hostname not in ("127.0.0.1", "localhost") or parsed.username or parsed.password or parsed.path or parsed.query or parsed.fragment:
    raise SystemExit("Use only a local disposable API instance")

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None

opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())

def request(method, path, data=None, token=None, status=200, form=False):
    payload = (urllib.parse.urlencode(data).encode() if form else json.dumps(data).encode()) if data is not None else None
    headers = {"Content-Type": "application/x-www-form-urlencoded" if form else "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    req = urllib.request.Request(base + path, data=payload, headers=headers, method=method)
    try:
        with opener.open(req, timeout=30) as response:
            code, result = response.status, json.load(response)
    except urllib.error.HTTPError as response:
        code, result = response.code, json.load(response)
    if code != status:
        raise AssertionError(f"{method} {path}: status {code} != {status}")
    print(f"{method} {path.split('/')[-1]}: {code}")
    return result.get("data", result)

assert request("GET", "/health")["database"] == "connected"
password = secrets.token_urlsafe(24)
common = {"password": password, "first_name": "Fixture", "last_name": "Synthetic", "latitude": -1.67, "longitude": 29.22}

def register(role, **extra):
    profile = {**common, "email": f"fixture-{uuid.uuid4()}@example.invalid", "role": role, **extra}
    response = request("POST", "/api/v1/auth/register", profile, status=201)
    login = request("POST", "/api/v1/auth/login", {"email": profile["email"], "password": password})
    assert login["user"]["role"] == role
    return login["token"]

hospital = register("hospital", hospital_name="Fictitious hospital")
donor = register("donor", blood_type="O-")
incompatible = register("donor", blood_type="A+")
request("GET", "/api/v1/hospitals/alerts", token=donor, status=403)
alert = request("POST", "/api/v1/hospitals/alerts", {"blood_type": "O+", "quantity_units": 1, "expires_in_hours": 2, "message": "Synthetic meeting instructions"}, hospital, status=201, form=True)
alert_id = alert["id"]
assert alert["expires_at"]
nearby = request("GET", "/api/v1/donors/nearby-alerts", token=donor)
assert any(a["id"] == alert_id and a["expires_at"] for a in nearby)
detail = request("GET", f"/api/v1/donors/alerts/{alert_id}", token=donor)
assert detail["expires_at"] == alert["expires_at"]
assert detail["message"] == "Synthetic meeting instructions"
assert request("GET", "/api/v1/hospitals/verification", token=hospital)["can_create_alert"] is True
request("POST", "/api/v1/donors/respond", {"alert_id": alert_id, "accept": True}, incompatible, status=403)
reply = request("POST", "/api/v1/donors/respond", {"alert_id": alert_id, "accept": True}, donor)
retry = request("POST", "/api/v1/donors/respond", {"alert_id": alert_id, "accept": True}, donor)
assert reply["response_id"] == retry["response_id"]
assert request("GET", "/api/v1/donors/active-response", token=donor)["confirmation_code"] == reply["confirmation_code"]
request("PATCH", "/api/v1/donors/status", {"status":"available"}, donor, status=409)
request("PATCH", f"/api/v1/hospitals/alerts/{alert_id}/complete", token=hospital, status=409)
request("GET", f"/api/v1/hospitals/alerts/{alert_id}/status", token=hospital)
request("POST", "/api/v1/hospitals/verify-donor", {"alert_id": alert_id, "confirmation_code": reply["confirmation_code"]}, hospital)
request("POST", "/api/v1/donors/respond", {"alert_id": alert_id, "accept": True}, donor, status=409)
history = request("GET", "/api/v1/donors/history", token=donor)
assert any(item["alert_id"] == alert_id and item["status"] == "completed" for item in history)
request("PATCH", f"/api/v1/hospitals/alerts/{alert_id}/complete", token=hospital)
assert request("GET", "/api/v1/donors/active-response",token=donor) is None
second=request("POST", "/api/v1/hospitals/alerts", {"blood_type":"O+","quantity_units":2}, hospital,status=201,form=True)
request("POST", "/api/v1/donors/respond", {"alert_id":second["id"],"accept":True},donor)
request("PATCH", f"/api/v1/hospitals/alerts/{second['id']}/cancel", {"reason":"Synthetic exercise"},hospital)
assert request("GET", "/api/v1/donors/active-response",token=donor) is None
assert request("GET", "/api/v1/auth/me", token=donor)["status"]=="available"
assert request("GET", "/api/v1/hospitals/stats",token=hospital)["active_alerts"]==0
print("PASS: synthetic registration, logins, role access, alert, expiry, compatibility, idempotent responses, confirmation, history and closure")
