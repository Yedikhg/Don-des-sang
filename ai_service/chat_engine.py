"""Deterministic demo guidance: no clinical verdicts or external data transfer."""
import unicodedata


def _normalized(text):
    return "".join(
        character for character in unicodedata.normalize("NFD", text.casefold())
        if not unicodedata.combining(character)
    )


def chat_with_donor(message, history=None, donor_name="", blood_type=""):
    """Guide the demo without determining medical eligibility."""
    msg = _normalized(message)
    if any(k in msg for k in ("urgence", "accident", "saigne")):
        reply = (
            "Pour une urgence réelle, contactez les secours locaux ou un établissement de soins. "
            "Cette application est une démonstration avec des données fictives."
        )
    elif any(k in msg for k in ("malade", "medicament", "poids", "age", "tatouage", "piercing", "eligible", "apte")):
        reply = (
            "Cet assistant de démonstration ne peut pas confirmer votre aptitude au don. "
            "Contactez un centre de don : son équipe médicale vous indiquera les conditions "
            "et effectuera l'évaluation nécessaire."
        )
    elif any(k in msg for k in ("alerte", "hopital", "proche")):
        reply = (
            "Dans le tableau de bord donneur, ouvrez les alertes à proximité. "
            "Vous pouvez consulter une alerte compatible et choisir de répondre dans ce parcours de démonstration."
        )
    elif any(k in msg for k in ("compte", "inscri", "commenc")):
        reply = (
            "Pour essayer l'application, créez un compte donneur avec des informations fictives, "
            "choisissez un groupe sanguin de test puis une position de démonstration. "
            "Vous pourrez ensuite ouvrir votre tableau de bord."
        )
    else:
        reply = (
            "Bonjour ! Je peux vous guider dans la démonstration d'Urgence-Sang : "
            "inscription, disponibilité et consultation des alertes. "
            "Les données sont fictives ; seul un professionnel d'un centre de don "
            "peut confirmer l'aptitude médicale au don. Que souhaitez-vous essayer ?"
        )
    return {"reply": reply, "eligible": None}


def generate_motivation(donor_name, blood_type, hospital_name, distance_km, urgency="high"):
    """Build a clearly fictitious preview without claiming a real emergency."""
    labels = {"critical": "Critique", "high": "Élevée", "medium": "Modérée"}
    return {
        "title": f"DEMO — Alerte {blood_type or 'test'}",
        "body": (
            f"{donor_name}, alertes de démonstration pour {hospital_name} "
            f"({distance_km:.1f} km), priorité {labels.get(urgency, 'Élevée')}. "
            "Aucune urgence réelle n'est signalée."
        ),
    }
