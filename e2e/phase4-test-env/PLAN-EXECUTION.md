# 🚀 Plan d'Exécution - Tests E2E Phase 4

**Date de création** : 2026-10-11  
**Statut** : ✅ Prêt à exécuter

---

## 📂 Structure Créée

```
e2e/phase4-test-env/
├── CAHIER-DE-RECETTE.md           ← 📋 Document de recette détaillé (64 scénarios)
├── PLAN-EXECUTION.md              ← 🚀 Ce fichier (guide d'exécution)
├── README.md                      ← 📖 Documentation technique
├── docker-compose.yml             ← 🐳 6 conteneurs (2 standard + 1 CP + 3 DP)
├── setup.sh                       ← ⚙️ Script démarrage infrastructure
├── config/
│   ├── apisix-standard-1.yml      ← Configuration APISIX standard #1
│   ├── apisix-standard-2.yml      ← Configuration APISIX standard #2
│   └── apisix-decoupled-node.yml  ← Configuration nœuds data plane
└── tests/
    ├── playwright.config.ts       ← Configuration Playwright
    ├── package.json               ← Dépendances npm
    ├── .gitignore                 ← Fichiers ignorés par git
    ├── 01-instances.spec.ts       ← Test 1 : Ajout instances
    ├── 02-nodes.spec.ts           ← Test 2 : Ajout nœuds
    ├── 03-apisix-objects.spec.ts  ← Test 3 : Objets APISIX
    ├── 04-badges.spec.ts          ← Test 4 : Badges temps réel
    ├── 05-route-testing.spec.ts   ← Test 5 : Test de routes
    ├── 06-node-crud.spec.ts       ← Test 6 : CRUD nœuds
    └── 07-config-propagation.spec.ts ← Test 7 : Propagation config
```

---

## ⚡ Démarrage Rapide (5 minutes)

### Terminal 1 : Infrastructure Docker

```bash
cd /home/usertn5/github_repo/kiro_ws/apisix/apisix-dashboard/multi-apisix-dashboard/e2e/phase4-test-env
./setup.sh
```

**Résultat attendu** :
```
✅ Docker Compose started
✅ 3 etcd instances ready
✅ 2 standard APISIX instances ready
✅ 3 decoupled data plane nodes ready
✅ Dashboard API responding
```

---

### Terminal 2 : Dashboard Backend

```bash
cd /home/usertn5/github_repo/kiro_ws/apisix/apisix-dashboard/multi-apisix-dashboard/api
go run cmd/main.go
```

**Résultat attendu** :
```
Server listening on :9000
```

---

### Terminal 3 : Dashboard Frontend

```bash
cd /home/usertn5/github_repo/kiro_ws/apisix/apisix-dashboard/multi-apisix-dashboard/web
DEV_BACKEND_URL=http://127.0.0.1:9000 pnpm dev
```

**Résultat attendu** :
```
VITE ready in 500ms
Local: http://localhost:3000
```

---

### Terminal 4 : Tests Playwright

```bash
cd /home/usertn5/github_repo/kiro_ws/apisix/apisix-dashboard/multi-apisix-dashboard/e2e/phase4-test-env/tests

# Installer les dépendances (première fois seulement)
npm install
npx playwright install chromium

# Lancer TOUS les tests
npx playwright test

# Ou lancer test par test
npx playwright test 01-instances.spec.ts
npx playwright test 02-nodes.spec.ts
npx playwright test 03-apisix-objects.spec.ts
npx playwright test 04-badges.spec.ts
npx playwright test 05-route-testing.spec.ts
npx playwright test 06-node-crud.spec.ts
npx playwright test 07-config-propagation.spec.ts
```

**Résultat attendu** :
```
Running 64 tests...
✓ 64 passed (5m)
```

---

## 🎯 Ordre d'Exécution des Tests

Les tests **DOIVENT** être exécutés dans l'ordre (configuration `fullyParallel: false`) :

```
1. setup.sh                    ← Démarre Docker (instances APISIX)
   ↓
2. Backend + Frontend          ← Démarre Dashboard
   ↓
3. Test 1: Instances           ← Enregistre 3 instances dans DB
   ↓
4. Test 2: Nodes               ← Attache 3 nœuds à instance découplée
   ↓
5. Test 3: APISIX Objects      ← Crée routes/services/etc.
   ↓
6. Test 4: Badges              ← Vérifie badges temps réel
   ↓
7. Test 5: Route Testing       ← Teste routes sur nœuds
   ↓
8. Test 6: Node CRUD           ← Opérations CRUD nœuds
   ↓
9. Test 7: Config Propagation  ← Propagation CP → DP
```

---

## 📊 Ports Utilisés

| Service | Admin API | Gateway | Control API | etcd |
|---------|-----------|---------|-------------|------|
| standard-1 | :9180 | :9080 | :9090 | :2379 |
| standard-2 | :9184 | :9084 | :9094 | :2380 |
| decoupled-cp | :9185 | - | - | :2381 |
| decoupled-node-1 | - | :9081 | :9091 | - |
| decoupled-node-2 | - | :9082 | :9092 | - |
| decoupled-node-3 | - | :9083 | :9093 | - |
| **Dashboard Backend** | **:9000** | - | - | - |
| **Dashboard Frontend** | **:3000** | - | - | - |

---

## ✅ Checklist Avant Exécution

- [ ] Docker est installé et démarré
- [ ] Go 1.27+ est installé
- [ ] Node.js 20+ et pnpm sont installés
- [ ] Aucun autre service n'utilise les ports 2379-2381, 9000, 3000, 9080-9185
- [ ] Au moins 4 GB de RAM disponibles
- [ ] `setup.sh` est exécutable (`chmod +x setup.sh`)

---

## 🐛 Dépannage Rapide

### ❌ "Port already in use"

```bash
# Trouver et tuer le processus
lsof -i :9000
kill -9 <PID>

# Ou nettoyer tout
docker-compose down -v
pkill -f "go run"
pkill -f "pnpm dev"
```

### ❌ "Dashboard API not responding"

```bash
# Vérifier le backend
curl http://localhost:9000/apisix/admin/health

# Relancer
cd api && go run cmd/main.go
```

### ❌ "Cannot connect to Docker daemon"

```bash
sudo systemctl start docker
sudo usermod -aG docker $USER
# Puis se reconnecter
```

### ❌ Tests Playwright échouent

```bash
# Mode debug
npx playwright test --debug

# Voir les traces
npx playwright show-trace trace.zip

# Headless off (voir le navigateur)
npx playwright test --headed
```

---

## 📈 Rapport de Test

Après exécution, consulter :

```bash
# Rapport HTML interactif
npx playwright show-report

# Résultats JSON
cat ../test-results/results.json

# Rapport complet dans le terminal
npx playwright test --reporter=list
```

---

## 🧹 Nettoyage

### Arrêter les services

```bash
# Docker
cd e2e/phase4-test-env
docker-compose down -v

# Backend (Ctrl+C dans terminal 2)
# Frontend (Ctrl+C dans terminal 3)
```

### Supprimer les données de test

```bash
# Volumes Docker
docker-compose down -v

# Artefacts Playwright
cd tests
rm -rf test-results/ playwright-report/ trace.zip
```

---

## 📚 Documents de Référence

| Document | Description | Emplacement |
|----------|-------------|-------------|
| **CAHIER-DE-RECETTE.md** | Recette détaillée (64 scénarios) | `./CAHIER-DE-RECETTE.md` |
| **README.md** | Documentation technique | `./README.md` |
| **Spec Phase 4** | Spécification fonctionnelle | `../../docs/phase4-spec.md` |
| **Tests Backend** | Rapport tests Go (78/78) | `../../.agents/tasks/test-report-backend-RESUME.md` |
| **Tests Frontend** | Rapport tests React (501/542) | `../../.agents/tasks/test-report-frontend-RESUME.md` |

---

## ⏱️ Durée Estimée

| Étape | Durée |
|-------|-------|
| Setup infrastructure | 2 min |
| Démarrage services | 1 min |
| Installation Playwright | 2 min (première fois) |
| Exécution tests (7 suites) | 5-8 min |
| **TOTAL** | **10-13 min** |

---

## 🎯 Objectif de Succès

- ✅ **7/7 suites de tests passent**
- ✅ **64/64 scénarios validés**
- ✅ **Couverture Phase 4 : 100%**
- ✅ **Aucune régression détectée**

---

## 🚦 Statut Actuel

| Composant | Statut | Commentaire |
|-----------|--------|-------------|
| Infrastructure Docker | ⬜ Non testé | À lancer avec `./setup.sh` |
| Backend API | ⬜ Non testé | À lancer avec `go run cmd/main.go` |
| Frontend UI | ⬜ Non testé | À lancer avec `DEV_BACKEND_URL=http://127.0.0.1:9000 pnpm dev` |
| Tests E2E | ⬜ Non testé | À lancer avec `npx playwright test` |

---

## 📝 Notes

- Les tests sont **idempotents** : peuvent être relancés plusieurs fois
- Le `setup.sh` nettoie les volumes Docker à chaque lancement
- Les instances/nœuds sont créés par les tests (pas par setup.sh)
- La propagation de config prend ~5 secondes (polling etcd)
- Les badges se mettent à jour toutes les 30 secondes (polling)

---

**Prêt à exécuter !** 🚀

Commencez par le **Terminal 1** (`./setup.sh`) et suivez l'ordre ci-dessus.
