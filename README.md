# Urgence-Sang

Urgence-Sang est une plateforme communautaire de mise en relation entre hopitaux et donneurs de sang en situation d urgence. Le projet combine un frontend web moderne, une API backend en Go, un microservice IA en Python et une base de donnees PostgreSQL/PostGIS pour accelerer la recherche de donneurs compatibles et proches geographiquement.

## Application en ligne

- **Interface :** https://urgence-sang-web.onrender.com
- **API :** https://urgence-sang-api.onrender.com/health
- **Assistant :** https://urgence-sang-assistant.onrender.com/health

Démonstration publique : utiliser uniquement des données fictives. Le parcours inscription, connexion, alerte compatible à proximité, réponse, confirmation par l’hôpital et historique est couvert par les vérifications locales. Ce site ne doit pas servir à traiter une urgence médicale réelle : la validation administrative des hôpitaux et les notifications Firebase ne sont pas opérationnelles dans cette démonstration. Le service de classement et l’assistant sont déployés séparément ; l’assistant fonctionne comme guide de démonstration déterministe sans service LLM distant, sans verdict d’aptitude médicale.

Les services gratuits peuvent redémarrer lentement après inactivité. L’ancienne base gratuite a expiré le **31 octobre 2026**. Un redéploiement nécessite une base PostgreSQL/PostGIS dédiée ; ne pas prétendre avoir restauré les anciennes données sans une sauvegarde.

## Vision du projet

L objectif du projet est simple : reduire le temps entre le signalement d un besoin critique en sang et la mobilisation de donneurs disponibles.

La plateforme permet :

- aux hopitaux de creer rapidement une alerte d urgence
- aux donneurs de s inscrire, declarer leur disponibilite et recevoir des alertes ciblees
- au systeme de filtrer les donneurs compatibles par groupe sanguin et proximite
- a un classement heuristique de prioriser les profils selon la distance et les dons précédents

## Probleme que nous resolvons

Dans de nombreuses situations, les banques de sang et les structures hospitalieres perdent un temps critique a contacter les bons profils au bon moment. Urgence-Sang apporte une reponse numerique avec :

- une gestion centralisee des alertes
- une recherche geographique des donneurs
- une compatibilite sanguine integree
- des notifications rapides
- un classement heuristique des donneurs et guide conversationnel de démonstration

## Architecture generale

Le projet est organise en trois briques principales :

### 1. Frontend web

Le frontend se trouve dans `frontend/`.

Il s agit d une application React + TypeScript construite avec Vite. Elle fournit :

- la page d accueil du projet
- l inscription des donneurs
- l inscription des hopitaux
- le tableau de bord donneur
- le tableau de bord hopital
- les ecrans d alertes critiques

Principales technologies frontend :

- React 19
- TypeScript
- Vite
- Tailwind CSS
- Framer Motion
- React Router
- Leaflet / React-Leaflet
- Recharts
- Sonner

### 2. Backend API

Le backend se trouve dans `backend/`.

Il s agit d une API developpee en Go avec Fiber. Elle gere :

- l authentification JWT
- les roles utilisateur (donneur, hopital, admin)
- la creation et le suivi des alertes
- la recherche des alertes proches pour les donneurs
- la validation des dons
- les statistiques et vues d administration
- l integration avec la base PostgreSQL
- l integration avec le microservice IA

Principales technologies backend :

- Go
- Fiber
- JWT
- PostgreSQL
- PostGIS
- Supabase Storage
- Firebase Cloud Messaging

### 3. Microservice IA

Le microservice IA se trouve dans `ai_service/`.

Il s agit d un service Python base sur Flask. Il fournit plusieurs fonctions intelligentes :

- classement des donneurs par priorite via `POST /rank`
- guide conversationnel non médical via `POST /chat`
- generation de messages de motivation via `POST /motivate`

Le classement est une formule pondérée (distance et historique de dons, facteur temporel indicatif), pas un modèle entraîné. Le guide ne sollicite aucune IA externe et ne détermine jamais l’aptitude médicale. L’API valide ses entrées et borne les requêtes. `AI_RANK_TOKEN` facultatif protège le classement s’il est renseigné sur Go et Flask.

## Structure du depot

```text
OCR_Project/
|- frontend/     Application web React + TypeScript
|- backend/      API REST en Go + Fiber
|- ai_service/   Microservice IA en Python + Flask
`- README.md     Documentation generale du projet
```

## Fonctionnement metier

Le flux principal du projet suit cette logique :

1. Un hopital cree une alerte avec un groupe sanguin, un niveau d urgence et une position.
2. Le backend recherche dans la base les donneurs compatibles et proches.
3. Le microservice IA classe les donneurs par probabilite de reponse rapide.
4. La démonstration affiche les alertes pertinentes à la consultation ; le système de notifications Firebase hérité n’est pas opérationnel et aucune notification externe n’est envoyée en mode démo.
5. Les donneurs peuvent accepter, refuser ou se rendre au point de don.
6. L hopital suit l evolution de l alerte et cloture l intervention.

## Endpoints principaux du backend

Le backend expose notamment les routes suivantes :

### Sante

- `GET /health`

### Authentification

- `POST /api/v1/auth/register`
- `POST /api/v1/auth/login`
- `GET /api/v1/auth/me`

### Hopitaux

- `POST /api/v1/hospitals/alerts`
- `GET /api/v1/hospitals/alerts`
- `GET /api/v1/hospitals/alerts/:id/status`
- `PATCH /api/v1/hospitals/alerts/:id/complete`
- `POST /api/v1/hospitals/verify-donor`
- `GET /api/v1/hospitals/stats`

### Donneurs

- `GET /api/v1/donors/nearby-alerts`
- `GET /api/v1/donors/alerts/:id`
- `PATCH /api/v1/donors/status`
- `PATCH /api/v1/donors/location`
- `POST /api/v1/donors/respond`
- `GET /api/v1/donors/history`
- `GET /api/v1/donors/stats`

### Administration

- `GET /api/v1/admin/pending-hospitals`
- `PATCH /api/v1/admin/verify-hospital/:id`
- `GET /api/v1/admin/stats`
- `GET /api/v1/admin/alerts`
- `GET /api/v1/admin/impact`

## Base de donnees

Le projet s appuie sur PostgreSQL avec PostGIS afin de gerer :

- les utilisateurs
- les hopitaux
- les alertes
- les reponses des donneurs
- les donnees geographiques
- les rapports d impact

Le schema SQL est disponible dans `backend/db/migrations.sql`.

## Variables d environnement

### Backend

Les principales variables du backend sont :

- `PORT`
- `DATABASE_URL`
- `JWT_SECRET`
- `JWT_EXPIRATION_HOURS`
- `AI_SERVICE_URL`
- `FIREBASE_SERVER_KEY`
- `SUPABASE_URL`
- `SUPABASE_SERVICE_KEY`
- `MAX_UPLOAD_SIZE_MB`

Exemple : `backend/.env.example`

### AI service

Le microservice IA utilise notamment :

- `GEMINI_API_KEY`

Exemple : `ai_service/.env.example`

## Lancement en local

## 1. Frontend

```bash
cd frontend
npm ci
npm run dev
```

Le frontend sera disponible en local sur Vite.

## 2. Backend

```bash
cd backend
cp .env.example .env
go mod download
go run ./cmd/main.go
```

## 3. Microservice IA

```bash
cd ai_service
python -m venv .venv
source .venv/bin/activate  # Windows: .venv\Scripts\activate
pip install -r requirements.txt
cp .env.example .env
PORT=5001 python app.py
```

## Déploiement Render actuel

L’interface et l’API ont été déployées sur Render depuis la branche `main`. Vérifier `/health` avant d’utiliser le parcours web ; l’ancienne base gratuite a expiré le 31 octobre 2026, une nouvelle base dédiée est requise.

- Construction de l’API : `cd backend && mkdir -p bin && go build -o bin/api ./cmd/main.go`
- Démarrage : `cd backend && ./bin/api`
- Interface : `cd frontend && npm ci --no-audit --no-fund && npm run build`
- Dossier public : `frontend/dist`
- Réécriture SPA : `/*` vers `/index.html` (HTTP 200).
- `VITE_API_URL` : `https://urgence-sang-api.onrender.com/api/v1`.
- `PUBLIC_API_URL` : `https://urgence-sang-api.onrender.com`.
- `DATABASE_NAME` : `urgence_sang_db`, une base logique distincte de celle d’Élevage.
- `DATABASE_URL` et `JWT_SECRET` : secrets dans Render uniquement.

Au démarrage, l’API initialise le schéma PostgreSQL/PostGIS dans sa base dédiée sans charger de compte administrateur prédéfini. Quand Supabase Storage n’est pas configuré, les fichiers sont conservés dans PostgreSQL ; les licences ne sont téléchargeables que par leur propriétaire ou un administrateur authentifié.

## Points forts du projet

- architecture modulaire
- separation claire entre interface, logique metier et intelligence applicative
- geolocalisation et filtrage spatial
- modele role-based pour la securite
- experience adaptee aux donneurs et aux hopitaux
- potentiel d impact social fort

## Statut actuel

Le depot contient deja :

- un frontend complet React/Vite
- un backend Go structure avec handlers, services et middleware
- un microservice Python de classement et de guide démo
- des exemples de configuration `.env`
- un schema de base de donnees
- des scripts utilitaires et de test

## Resume

Urgence-Sang est une plateforme numerique d urgence transfusionnelle qui connecte les hopitaux et les donneurs de sang en temps reel. Le projet repose sur un frontend moderne, un backend Go structuré et un microservice Python de classement pour accélérer la mobilisation des bons donneurs au bon moment.


## Démarrer une démonstration locale de zéro (données fictives exclusivement)

Prérequis : Go **1.26.12**, Node.js 24, Python 3.12, PostgreSQL 16 avec PostGIS 3.5 (Docker facultatif). Pour un environnement jetable local :

```sh
docker run --rm -d --name urgence-sang-db -p 127.0.0.1:5432:5432 \
  -e POSTGRES_PASSWORD=local-demo-password -e POSTGRES_DB=urgence_sang_demo \
  postgis/postgis:16-3.5
cd backend
export DATABASE_URL='postgres://postgres:local-demo-password@localhost:5432/urgence_sang_demo?sslmode=disable'
export DATABASE_AUTO_MIGRATE=true
export JWT_SECRET="$(openssl rand -hex 32)"
export DEMO_MODE=true
export PUBLIC_API_URL=http://localhost:8080
export AI_SERVICE_URL=http://localhost:5001
go run ./cmd/main.go
```

Puis lancer l'assistant sur le port 5001 et le frontend (`npm ci && npm run dev`). Le schéma initialise uniquement les référentiels ; aucun compte administrateur, mot de passe ou donnée personnelle n’est créé par défaut. Inscrivez un hôpital fictif et un donneur fictif de groupe compatible, proches géographiquement. Pour tester rapidement l'interface, la page d'accueil propose une simulation sans compte ni écriture serveur.

Hébergement : `DATABASE_AUTO_MIGRATE=true` initialise directement une **base dédiée existante** ; `DATABASE_NAME` reste disponible pour un serveur vous autorisant à créer une base logique. Ne pas configurer les deux simultanément. `DEMO_MODE=true` permet seulement la création d'alertes sans approbation d'hôpital dans une démo isolée. Le défaut est `false` et exige l'approbation. Un JWT avec secret privé d’au moins 32 caractères est obligatoire. Ne configurez jamais Firebase avec des données réelles pour la démonstration.

## Contrôles reproductibles

```sh
# API (base PostgreSQL/PostGIS jetable sur localhost seulement)
cd backend
export DATABASE_TEST_URL='postgres://postgres:local-demo-password@localhost:5432/urgence_sang_demo?sslmode=disable'
go test -v ./...
go vet ./...
go build ./cmd/main.go
# Sur une API démo locale démarrée avec une base fraîche, uniquement :
python3 tests/smoke_demo.py http://127.0.0.1:8080
# Interface
cd ../frontend
npm ci && npm run lint && npm test && npm run build && npm audit --omit=dev
# Assistant (dans l'environnement Python)
cd ../ai_service
python -m unittest discover -p 'test_*.py' -v
python -m compileall -q .
```

Les tests Go d’intégration créent des bases jetables sur l’instance locale ; n’utilisez jamais une URL de production. Ils couvrent les réponses incompatibles/expirées, l’idempotence, la validation du compte hôpital, la confirmation atomique, le stockage des documents, les migrations et les dates d'expiration. L'assistant est informatif uniquement. La mise en service médicale réelle nécessite notamment une procédure administrative, des contrôles cliniques, une revue de confidentialité, et une infrastructure Fiable ; cette démonstration n'est pas un dispositif de soin.

### Parcours fonctionnel de démonstration (version portfolio)

- Donneur : disponibilité déclarée, alertes compatibles dans un rayon de 10 km, une participation active à la fois et places limitées au nombre d'unités demandé. Le code de confirmation est récupéré côté serveur après rechargement. L'abandon libère la place; une alerte annulée/expirée ne permet plus d'accepter. Actualisation dans la page ouverte, pas de SMS/email/push externe annoncé.
- Hôpital : formulaire d'alerte (message pratique sans nom ni information médicale), suivi des participations, clôture seulement quand l'objectif de confirmations est atteint, annulation et historique. Les coordonnées du donneur ne sont visibles que pendant sa participation à une alerte encore active. Les ETA sont des estimations et ne sont pas des temps de réponse garantis.
- Administration : espace `/admin/dashboard`, liste des comptes et justificatifs privés, approbation, rejet avec motif, révocation; décisions historisées en base. Une révocation annule les alertes concernées. Un établissement peut resoumettre un document et reste bloqué jusqu'à une nouvelle approbation. Les statistiques sont calculées sur les opérations enregistrées; elles ne prouvent ni aptitude clinique ni vies sauvées.
- Justificatifs et vidéos sont protégés par JWT et règles d'accès; ne téléverser que des documents et vidéos synthétiques pour cette démo. Aucun contenu patient. Les fichiers externes publics hérités ne sont pas utilisés par les nouveaux parcours.

**Administration privée :** le serveur ne crée jamais de compte administrateur par défaut et n'accepte pas `role=admin` à l'inscription. L'opérateur peut créer un compte neuf depuis un terminal de confiance, après initialisation de la base dédiée, en utilisant les variables d'environnement `DATABASE_URL`, `BOOTSTRAP_ADMIN_CONFIRM` (= nom exact de la base dédiée), `BOOTSTRAP_ADMIN_EMAIL` et `BOOTSTRAP_ADMIN_PASSWORD` (16–72 octets, valeur privée). Exécuter `cd backend && go run ./cmd/bootstrap-admin`. La commande refuse les doublons et ne modifie ni ne promeut un compte existant. Ne pas enregistrer les secrets dans GitHub, les logs, ni les variables frontend. Le parcours public demeure disponible sans créer un compte admin.

La migration reste idempotente et conserve les lignes déjà existantes ; elle ajoute les états de vérification, l'historique des décisions, les champs d'annulation et le message, sans injecter d'utilisateur réel. Les tests d'intégration de la revue et du bootstrap utilisent exclusivement une instance locale jetable. Ce projet reste une application de coordination en démonstration et non un système de décision médicale ou une garantie de disponibilité d'urgence.
