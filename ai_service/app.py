import hmac
import os
import threading
import time
from collections import OrderedDict

from dotenv import load_dotenv
from flask import Flask, jsonify, request
from flask_cors import CORS
from werkzeug.exceptions import BadRequest, RequestEntityTooLarge, UnsupportedMediaType

from chat_engine import chat_with_donor, generate_motivation
from matcher import rank_donors

load_dotenv()

DEFAULT_ORIGINS = (
    "http://localhost:5173", "http://localhost:5174", "http://localhost:8080",
    "http://127.0.0.1:5173", "http://127.0.0.1:5174",
    "https://urgence-sang-web.onrender.com", "https://urgence-sang.netlify.app",
    "https://blood-emergency-azure.vercel.app",
    "https://blood-emergency-yedikhgs-projects.vercel.app",
    "https://blood-emergency-git-main-yedikhgs-projects.vercel.app",
    "https://don-des-sang.vercel.app",
    "https://don-des-sang-git-main-yedikhgs-projects.vercel.app",
)
BLOOD_TYPES = {"", "A+", "A-", "B+", "B-", "AB+", "AB-", "O+", "O-"}
POST_ENDPOINTS = {"/rank", "/chat", "/motivate"}
app = Flask(__name__)
app.config.update(
    MAX_CONTENT_LENGTH=256 * 1024,
    AI_RANK_TOKEN=os.getenv("AI_RANK_TOKEN", ""),
    AI_REQUESTS_PER_MINUTE=max(1, int(os.getenv("AI_REQUESTS_PER_MINUTE", "120"))),
)
configured_origins = os.getenv("AI_ALLOWED_ORIGINS")
origins = DEFAULT_ORIGINS if configured_origins is None else tuple(
    origin.strip() for origin in configured_origins.split(",") if origin.strip()
)
# Never accept wildcard/custom regex origins; CORS is not authentication.
if any(not origin.startswith(("http://", "https://")) or
       any(character in origin for character in "*?[](){}|\\") for origin in origins):
    raise ValueError("AI_ALLOWED_ORIGINS must contain literal HTTP(S) origins")
CORS(app, origins=list(origins), methods=["GET", "POST", "OPTIONS"],
     allow_headers=["Content-Type", "Authorization"])

# Bounded, per-process fixed-minute limiter. The reverse proxy / ingress is
# expected to provide additional distributed limits for a public deployment.
# Trust the connection address, not client-supplied forwarded headers.
_rate_lock = threading.Lock()
_rate_counts = OrderedDict()
_rate_window = None
_global_count = 0


@app.before_request
def guard_request():
    global _rate_window, _global_count
    if request.method != "POST" or request.path not in POST_ENDPOINTS:
        return None
    token = app.config["AI_RANK_TOKEN"]
    if request.path == "/rank" and token:
        supplied = request.headers.get("Authorization", "")
        if not hmac.compare_digest(supplied.encode(), ("Bearer " + token).encode()):
            return jsonify(error="Authentification requise"), 401
    now = int(time.monotonic() // 60)
    key = (request.remote_addr or "unknown", request.path)
    limit = app.config["AI_REQUESTS_PER_MINUTE"]
    with _rate_lock:
        if now != _rate_window:
            _rate_window = now
            _rate_counts.clear()
            _global_count = 0
        if _rate_counts.get(key, 0) >= limit or _global_count >= limit * 20:
            return jsonify(error="Trop de requêtes, réessayez dans un instant"), 429, {"Retry-After": "60"}
        if key not in _rate_counts and len(_rate_counts) >= 4096:
            return jsonify(error="Trop de requêtes, réessayez dans un instant"), 429, {"Retry-After": "60"}
        _rate_counts[key] = _rate_counts.get(key, 0) + 1
        _global_count += 1
    return None


@app.errorhandler(RequestEntityTooLarge)
def body_too_large(_error):
    return jsonify(error="Corps JSON trop volumineux"), 413


@app.errorhandler(BadRequest)
@app.errorhandler(UnsupportedMediaType)
def bad_body(_error):
    return jsonify(error="Corps JSON invalide"), 400


def read_object():
    data = request.get_json()
    if not isinstance(data, dict):
        raise ValueError("Corps JSON invalide")
    return data


def text_field(value, field, maximum, required=False):
    if not isinstance(value, str) or len(value) > maximum or (required and not value.strip()):
        raise ValueError(f"Champ {field} invalide")
    return value.strip()


def number_field(value, field, minimum, maximum):
    if type(value) not in (int, float) or not minimum <= value <= maximum:
        raise ValueError(f"Champ {field} invalide")
    return float(value)


def coordinates(value):
    if not isinstance(value, dict):
        raise ValueError("Coordonnées invalides")
    return (
        number_field(value.get("lat"), "lat", -90, 90),
        number_field(value.get("lng"), "lng", -180, 180),
    )


def blood_type(value):
    result = text_field(value, "blood_type", 3)
    if result not in BLOOD_TYPES:
        raise ValueError("Champ blood_type invalide")
    return result


@app.get("/")
@app.get("/health")
def health():
    return jsonify(
        status="ok", service="urgence-sang-ai", version="1.1.0",
        message="Service de démonstration Urgence-Sang",
        gemini="disabled in demo",
        mode="demonstration",
    )


@app.post("/rank")
def rank():
    try:
        data = read_object()
        lat, lng = coordinates(data.get("hospital_loc"))
        blood_type(data.get("blood_type", ""))
        donors = data.get("donors", [])
        if not isinstance(donors, list) or len(donors) > 1000:
            raise ValueError("Liste donors invalide (maximum 1000)")
        seen = set()
        valid_donors = []
        for donor in donors:
            donor_lat, donor_lng = coordinates(donor)
            donor_id = text_field(donor.get("id"), "id", 120, required=True)
            if donor_id in seen:
                raise ValueError("Identifiant donneur dupliqué")
            seen.add(donor_id)
            history = donor.get("history", 0)
            if type(history) is not int or not 0 <= history <= 1_000_000:
                raise ValueError("Champ history invalide")
            blood_type(donor.get("blood_type", ""))
            valid_donors.append({"id": donor_id, "lat": donor_lat, "lng": donor_lng, "history": history})
    except ValueError as error:
        return jsonify(error=str(error)), 400
    ranked = rank_donors(lat, lng, valid_donors)
    return jsonify(ranked_ids=[donor["id"] for donor in ranked],
                   scores={donor["id"]: donor["score"] for donor in ranked}, details=ranked)


@app.post("/chat")
def chat():
    try:
        data = read_object()
        message = text_field(data.get("message"), "message", 2000, required=True)
        history = data.get("history", [])
        if not isinstance(history, list) or len(history) > 40:
            raise ValueError("Historique invalide (maximum 40)")
        for item in history:
            if not isinstance(item, dict) or item.get("role") not in ("user", "assistant"):
                raise ValueError("Historique invalide")
            text_field(item.get("content"), "content", 2000)
        name = text_field(data.get("donor_name", ""), "donor_name", 120)
        group = blood_type(data.get("blood_type", ""))
    except ValueError as error:
        return jsonify(error=str(error)), 400
    return jsonify(chat_with_donor(message, history, name, group))


@app.post("/motivate")
def motivate():
    try:
        data = read_object()
        name = text_field(data.get("donor_name", "Donneur"), "donor_name", 120)
        group = blood_type(data.get("blood_type", ""))
        hospital = text_field(data.get("hospital_name", "l'hôpital"), "hospital_name", 120)
        distance = number_field(data.get("distance_km", 0), "distance_km", 0, 20000)
        urgency = data.get("urgency", "high")
        if urgency not in ("critical", "high", "medium"):
            raise ValueError("Champ urgency invalide")
    except ValueError as error:
        return jsonify(error=str(error)), 400
    return jsonify(generate_motivation(name, group, hospital, distance, urgency))


if __name__ == "__main__":
    port = int(os.getenv("PORT", 7860))
    app.run(host="127.0.0.1", port=port, debug=False)
