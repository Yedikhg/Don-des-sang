---
title: Urgence Sang AI
emoji: 🩸
colorFrom: red
colorTo: gray
sdk: docker
app_port: 7860
---

# Urgence-Sang — Service de démonstration

Service Python/Flask pour classer des **donneurs fictifs**, expliquer les écrans de démonstration et prévisualiser des messages. Ce service ne constitue ni une urgence médicale réelle, ni un outil d'évaluation d'aptitude au don.

## Installation locale

Python 3.11+.

```bash
python -m venv .venv
source .venv/bin/activate
pip install -r requirements.txt
cp .env.example .env
python app.py
```

Depuis Windows PowerShell : activer avec `.venv\Scripts\Activate.ps1`. L'API locale écoute sur `127.0.0.1:5001` avec le fichier exemple. Pour un déploiement, utiliser Gunicorn : `gunicorn --bind 0.0.0.0:$PORT app:app`. L'image Docker utilise le port 7860.

## API

Toutes les réponses des routes POST nécessitent un corps JSON objet. Entrées invalides : HTTP 400 ; corps supérieur à 256 KiB : HTTP 413 ; limite atteinte : HTTP 429.

### GET /health

Indique l'état du service et le mode démonstration. Aucune clé d'un modèle distant n'est nécessaire.

### POST /rank

Classe des profils déjà présélectionnés par le backend Go. Il ne détermine pas leur aptitude. Le score est une heuristique, pas une probabilité clinique ni un modèle entraîné : distance × 0,4 + historique de dons × 0,3 + indice horaire de trafic × 0,3.

```json
{
  "hospital_loc": {"lat": -1.67, "lng": 29.22},
  "blood_type": "O+",
  "donors": [
    {"id": "demo-1", "lat": -1.67, "lng": 29.22, "history": 5, "blood_type": "O-"}
  ]
}
```

Retourne `ranked_ids`, `scores` et `details`. Limite : 1000 profils par requête, identifiants uniques et coordonnées valides. Une liste vide est acceptée.

### POST /chat

```json
{
  "message": "Comment consulter les alertes ?",
  "history": [],
  "donor_name": "Demo",
  "blood_type": "O-"
}
```

Retourne `{"reply":"...", "eligible":null}`. L'assistant utilise des règles déterministes pour expliquer le parcours, sans verdict médical, ni appel à Gemini ou à une autre API externe. Il peut fonctionner hors ligne et ne transmet pas les messages à un tiers. Les messages sont limités à 2000 caractères ; historique de 40 entrées maximum.

### POST /motivate

```json
{
  "donor_name": "Demo",
  "blood_type": "O-",
  "hospital_name": "Centre de test",
  "distance_km": 2.3,
  "urgency": "critical"
}
```

Retourne `title` et `body` clairement étiquetés comme simulation, sans appeler un fournisseur de notifications ni signaler une urgence réelle.

## Sécurité et configuration

- `AI_RANK_TOKEN` : facultatif pour compatibilité avec les déploiements existants. Pour restreindre la route interservices `/rank`, configurer la même valeur dans les deux services et envoyer `Authorization: Bearer <token>` depuis Go. Ne jamais exposer ce secret au frontend.
- `AI_ALLOWED_ORIGINS` : liste séparée par virgules d'origines HTTP(S) littérales autorisées. Par défaut, seules les origines locales et les URLs historiques documentées de la démo sont autorisées. CORS ne constitue pas une authentification.
- `AI_REQUESTS_PER_MINUTE` : défaut 120 requêtes POST par minute/adresse de connexion/route, avec une limite globale locale supplémentaire. Limiteur à état borné, en mémoire par processus ; en environnement multi-instance, compléter par un limiteur partagé au reverse proxy. L'adresse de connexion peut être celle du proxy : ne pas considérer cette limite comme une protection DDoS complète. Aucun en-tête client de type X-Forwarded-For n'est accepté comme preuve d'identité.
- Les données doivent rester fictives. Aucune dépense liée à un modèle distant et aucun appel à un LLM ne sont effectués.

## Tests

Depuis le dossier racine du dépôt :

```bash
python -m unittest discover -s ai_service -p 'test_*.py' -v
python -m compileall -q ai_service
```

Les tests vérifient les entrées incorrectes, limites, CORS, authentification facultative et absence de verdict médical.
