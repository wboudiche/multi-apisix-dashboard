# Phase 4 E2E Tests - Guide d'utilisation

Tests end-to-end pour la fonctionnalité Phase 4: Supervision des nœuds Data Plane.

## Architecture testée

- **1 etcd** partagé (port 2379)
- **1 instance APISIX standard** (ports 9080/9180/9090)
- **1 nœud data plane** (ports 9081/9091)
- **Backend Dashboard** (port 9000)
- **Frontend Dashboard** (port 5173/ui)

## Prérequis

```bash
# 1. Démarrer l'infrastructure Docker
cd e2e/phase4-test-env
./start-docker.sh

# 2. Démarrer le backend Dashboard
cd ../../api
./start-backend.sh

# 3. Démarrer le frontend Dashboard
cd ..
DEV_BACKEND_URL=http://127.0.0.1:9000 pnpm dev
```

Le frontend sera accessible à: `http://127.0.0.1:5173/ui`

## Exécuter les tests

### Tests complets (avec cleanup automatique)

```bash
cd e2e/phase4-test-env/tests

# Tous les tests en mode headed (visible)
npx playwright test --headed --workers=1

# Un seul fichier de test
npx playwright test 01-instances.spec.ts --headed --workers=1

# Mode headless (CI)
npx playwright test
```

### Cleanup manuel

Si vous voulez nettoyer les données sans relancer les tests:

```bash
cd e2e/phase4-test-env
./cleanup-dashboard.sh
```

### Reset complet (Docker + données)

Pour repartir complètement de zéro:

```bash
cd e2e/phase4-test-env
docker-compose down -v
./start-docker.sh
```

## Structure des tests

| Fichier | Description | Tests |
|---------|-------------|-------|
| `01-instances.spec.ts` | Création instances | ✅ 4/4 |
| `02-nodes.spec.ts` | Gestion nœuds | 🔄 À valider |
| `03-apisix-objects.spec.ts` | Routes, services, upstreams | 📝 À adapter |
| `04-badges.spec.ts` | Badges de santé | 📝 À adapter |
| `05-route-testing.spec.ts` | Test de routes | 📝 À adapter |
| `06-node-crud.spec.ts` | CRUD nœuds | 📝 À adapter |
| `07-config-propagation.spec.ts` | Propagation CP→DP | 📝 À adapter |

## Configuration

### Vitesse d'exécution

Modifiez `slowMo` dans `playwright.config.ts`:

```typescript
launchOptions: {
  slowMo: 300, // Millisecondes entre chaque action
}
```

- `0` = vitesse maximale
- `300` = vitesse normale (recommandé pour observer)
- `800+` = très lent (debug détaillé)

### Authentification

L'authentification est gérée automatiquement:
1. `global-setup.ts` se connecte une fois avec admin/admin
2. L'état est sauvegardé dans `.auth/user.json`
3. Tous les tests réutilisent cet état

Identifiants par défaut: `admin` / `admin`

## Debugging

### Voir les traces

```bash
npx playwright show-report ../playwright-report
```

### Mode debug interactif

```bash
npx playwright test --debug
```

### Screenshots et vidéos

Automatiquement capturés en cas d'échec dans `test-results/`

## Nettoyage automatique

Le `global-setup.ts` nettoie automatiquement:
- ✅ Instances Dashboard
- ✅ Nœuds data plane
- ✅ État d'authentification

Sont préservés:
- ❌ Données APISIX (routes, services) dans etcd
- ❌ Containers Docker

## Troubleshooting

### "Connection refused"

Le backend ou frontend n'est pas démarré:
```bash
# Backend
cd api && ./start-backend.sh

# Frontend  
DEV_BACKEND_URL=http://127.0.0.1:9000 pnpm dev
```

### "etcd connection failed"

Les containers Docker ne sont pas démarrés:
```bash
cd e2e/phase4-test-env
./start-docker.sh
```

### "Login failed"

Vérifiez que le frontend et backend sont bien sur les bons ports:
- Frontend: `http://127.0.0.1:5173/ui`
- Backend: `http://localhost:9000`

### Tests échouent après modifications

Nettoyez l'état:
```bash
cd e2e/phase4-test-env
./cleanup-dashboard.sh
rm -rf tests/.auth
```

## CI/CD

Pour l'intégration continue:

```bash
# Mode headless, sans cleanup interactif
npx playwright test --workers=1

# Avec rapport HTML
npx playwright test --reporter=html
```

## Contribution

Lors de l'ajout de nouveaux tests:
1. Utilisez `.serial` pour les tests qui doivent s'exécuter dans l'ordre
2. Réutilisez l'état d'authentification (déjà configuré)
3. Attendez les éléments avec des timeouts généreux (5-10s)
4. Utilisez des sélecteurs stables (texte, placeholders, pas de classes CSS)
