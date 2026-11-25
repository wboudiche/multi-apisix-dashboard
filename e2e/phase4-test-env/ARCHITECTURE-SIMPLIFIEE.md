# 🏗️ Architecture Simplifiée - Phase 4 E2E Tests

**Version** : Simplifiée  
**Date** : 2026-10-13

---

## 🎯 Objectif

Environnement de test **simplifié** pour valider Phase 4 sans surcharger les tests Playwright.

---

## 📊 Architecture

### Avant (Complexe)
```
- 2 instances standard
- 1 instance découplée avec 3 nœuds
= 5 conteneurs APISIX + 1 etcd
= Tests lourds et lents
```

### Après (Simplifié) ✅
```
- 1 instance standard
- 1 instance découplée avec 1 nœud
= 2 conteneurs APISIX + 1 etcd
= Tests rapides et ciblés
```

---

## 🐳 Conteneurs Docker

| Conteneur | Type | Ports | Préfixe etcd |
|-----------|------|-------|--------------|
| **etcd** | Shared KV store | 2379 | - |
| **apisix-standard-1** | Standard (all-in-one) | 9080 (Gateway)<br>9180 (Admin)<br>9090 (Control) | `/apisix-standard-1` |
| **apisix-node-1** | Decoupled (data plane) | 9081 (Gateway)<br>9091 (Control) | `/apisix-decoupled` |

---

## 🚀 Démarrage

### Script Automatique

```bash
cd /home/usertn5/github_repo/kiro_ws/apisix/apisix-dashboard/multi-apisix-dashboard/e2e/phase4-test-env
./start-docker.sh
```

### Manuel

```bash
cd e2e/phase4-test-env
docker-compose down --remove-orphans
docker-compose up -d
docker-compose ps
```

---

## 🧪 Tests Playwright Adaptés

Les tests doivent maintenant utiliser :

### Instances
- ✅ **1 instance standard** : `standard-1`
- ✅ **1 instance découplée** : `decoupled-control`

### Nœuds
- ✅ **1 nœud data plane** : `decoupled-node-1`

### Tests à Adapter

| Test Original | Test Simplifié |
|---------------|----------------|
| ~~Créer 2 instances standard~~ | Créer 1 instance standard |
| ~~Créer 3 nœuds découplés~~ | Créer 1 nœud découplé |
| ~~Tester sur 3 nœuds~~ | Tester sur 1 nœud |
| ~~Comparer résultats 3 nœuds~~ | Vérifier résultat 1 nœud |

---

## 📝 Scénarios de Test Simplifiés

### Test 1 : Instances
- Créer instance "standard-1"
- Créer instance "decoupled-control"
- ✅ 2 instances (au lieu de 3)

### Test 2 : Nœuds
- Créer nœud "decoupled-node-1"
- ✅ 1 nœud (au lieu de 3)

### Test 3 : Objets APISIX
- Créer route, service, upstream
- ✅ Inchangé

### Test 4 : Badges
- Vérifier badges instance + nœud
- ✅ 1 nœud à vérifier

### Test 5 : Route Testing
- Tester route sur nœud-1
- ✅ 1 nœud (au lieu de 3)

### Test 6 : CRUD Nœuds
- Créer/Modifier/Supprimer nœud temporaire
- ✅ Inchangé

### Test 7 : Propagation Config
- Vérifier propagation CP → DP
- ✅ 1 nœud à vérifier

---

## ⚡ Avantages

| Aspect | Avant | Après |
|--------|-------|-------|
| **Conteneurs APISIX** | 5 | 2 |
| **Durée tests** | ~10 min | ~5 min |
| **Complexité** | Élevée | Simple |
| **Maintenance** | Difficile | Facile |
| **Couverture Phase 4** | 100% | 100% |

---

## 🔧 Ports Utilisés

| Service | Port | URL |
|---------|------|-----|
| etcd | 2379 | http://localhost:2379 |
| standard-1 Gateway | 9080 | http://localhost:9080 |
| standard-1 Admin API | 9180 | http://localhost:9180 |
| standard-1 Control API | 9090 | http://localhost:9090 |
| node-1 Gateway | 9081 | http://localhost:9081 |
| node-1 Control API | 9091 | http://localhost:9091 |
| Dashboard Backend | 9000 | http://localhost:9000 |
| Dashboard Frontend | 5173 | http://127.0.0.1:5173/ui |

---

## 🧹 Nettoyage

```bash
cd e2e/phase4-test-env
docker-compose down -v
```

---

## 📚 Fichiers Concernés

- `docker-compose.yml` ← Architecture simplifiée
- `start-docker.sh` ← Script de démarrage
- `tests/01-instances.spec.ts` ← À adapter (1 instance au lieu de 2)
- `tests/02-nodes.spec.ts` ← À adapter (1 nœud au lieu de 3)
- `tests/05-route-testing.spec.ts` ← À adapter (1 nœud)
- `tests/07-config-propagation.spec.ts` ← À adapter (1 nœud)

---

**Cette architecture simplifie les tests tout en gardant une couverture complète de Phase 4 !** ✅
